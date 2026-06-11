package storage

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"

	_ "modernc.org/sqlite" // 纯 Go SQLite 驱动, 注册为 "sqlite"

	"github.com/x-haose/tg-checkin/internal/core"
	"github.com/x-haose/tg-checkin/internal/infra/storage/sqlitedb"
)

//go:embed schema.sql
var schemaSQL string

// SQLite 是 core.Repository 的 SQLite 实现 (查询由 sqlc 生成)。
type SQLite struct {
	db *sql.DB
	q  *sqlitedb.Queries
}

// NewSQLite 打开 (或创建) 数据库, 跑 goose 迁移到最新, 返回仓库。
func NewSQLite(path string) (*SQLite, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	// 幂等建表: 新库建好, 老库 (表已存在) 原样跳过。
	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("初始化表结构失败: %w", err)
	}
	// 迁移: 给已存在的老库补上新增列 (CREATE IF NOT EXISTS 不会改已有表)。
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("迁移数据库失败: %w", err)
	}
	return &SQLite{db: db, q: sqlitedb.New(db)}, nil
}

// addedColumns 是历次 schema 演进中新增的列。每条都是幂等的 ADD COLUMN:
// 仅当列不存在时执行。新库由 schema.sql 一次建全, 这里对新库是 no-op。
var addedColumns = []struct{ table, name, ddl string }{
	{"tasks", "topic_id", `ALTER TABLE tasks ADD COLUMN topic_id INTEGER NOT NULL DEFAULT 0`},
	{"tasks", "topic_title", `ALTER TABLE tasks ADD COLUMN topic_title TEXT NOT NULL DEFAULT ''`},
	{"tasks", "last_run_date", `ALTER TABLE tasks ADD COLUMN last_run_date TEXT NOT NULL DEFAULT ''`},
	{"run_logs", "reply", `ALTER TABLE run_logs ADD COLUMN reply TEXT NOT NULL DEFAULT ''`},
	{"tasks", "verify", `ALTER TABLE tasks ADD COLUMN verify INTEGER NOT NULL DEFAULT 0`},
	{"tasks", "success_words", `ALTER TABLE tasks ADD COLUMN success_words TEXT NOT NULL DEFAULT '[]'`},
	{"tasks", "last_success_date", `ALTER TABLE tasks ADD COLUMN last_success_date TEXT NOT NULL DEFAULT ''`},
	{"run_logs", "kind", `ALTER TABLE run_logs ADD COLUMN kind TEXT NOT NULL DEFAULT 'sent'`},
	{"tasks", "account_id", `ALTER TABLE tasks ADD COLUMN account_id TEXT NOT NULL DEFAULT ''`},
	{"run_logs", "account_id", `ALTER TABLE run_logs ADD COLUMN account_id TEXT NOT NULL DEFAULT ''`},
}

// accountIndexes 在 migrate() 末尾统一建 (老库需先补 account_id 列才能建索引,
// 放 schema.sql 会让升级库在补列前执行而失败)。
var accountIndexes = []string{
	`CREATE INDEX IF NOT EXISTS idx_tasks_account ON tasks (account_id)`,
	`CREATE INDEX IF NOT EXISTS idx_run_logs_account ON run_logs (account_id, at DESC)`,
}

// migrate 把已存在的旧库平滑升级到当前 schema (补列, 不丢数据)。
func migrate(db *sql.DB) error {
	for _, c := range addedColumns {
		has, err := hasColumn(db, c.table, c.name)
		if err != nil {
			return err
		}
		if has {
			continue
		}
		if _, err := db.Exec(c.ddl); err != nil {
			return fmt.Errorf("新增列 %s.%s 失败: %w", c.table, c.name, err)
		}
		// 新增 last_success_date 时回填: 老任务都是 "发送即成功", 其 last_run_date 即成功日期,
		// 不回填会导致升级后首次成功把 streak 误重置为 1。
		if c.table == "tasks" && c.name == "last_success_date" {
			if _, err := db.Exec(`UPDATE tasks SET last_success_date = last_run_date WHERE last_success_date = '' AND status = 'done'`); err != nil {
				return fmt.Errorf("回填 last_success_date 失败: %w", err)
			}
		}
	}
	for _, ddl := range accountIndexes {
		if _, err := db.Exec(ddl); err != nil {
			return fmt.Errorf("建账号索引失败: %w", err)
		}
	}
	return nil
}

// hasColumn 判断某表是否已含某列。
// pragma_table_info 是表值函数, 参数可正常绑定 —— 全参数化, 杜绝拼接注入面。
func hasColumn(db *sql.DB, table, col string) (bool, error) {
	var n int
	const q = "SELECT COUNT(*) FROM pragma_table_info(?1) WHERE name = ?2"
	if err := db.QueryRow(q, table, col).Scan(&n); err != nil {
		return false, fmt.Errorf("检查列 %s.%s 失败: %w", table, col, err)
	}
	return n > 0, nil
}

// Close 关闭底层连接。
func (s *SQLite) Close() error { return s.db.Close() }

// ---- core.Repository 实现 ----

func (s *SQLite) Tasks() ([]core.CheckinTask, error) {
	rows, err := s.q.ListTasks(context.Background())
	if err != nil {
		return nil, fmt.Errorf("查询任务失败: %w", err)
	}
	out := make([]core.CheckinTask, 0, len(rows))
	for _, r := range rows {
		out = append(out, toCoreTask(r))
	}
	return out, nil
}

func (s *SQLite) TasksByAccount(accountID string) ([]core.CheckinTask, error) {
	rows, err := s.q.ListTasksByAccount(context.Background(), accountID)
	if err != nil {
		return nil, fmt.Errorf("按账号查询任务失败: %w", err)
	}
	out := make([]core.CheckinTask, 0, len(rows))
	for _, r := range rows {
		out = append(out, toCoreTask(r))
	}
	return out, nil
}

func (s *SQLite) DeleteTasksByAccount(accountID string) error {
	if err := s.q.DeleteTasksByAccount(context.Background(), accountID); err != nil {
		return fmt.Errorf("按账号删除任务失败: %w", err)
	}
	return nil
}

func (s *SQLite) Task(id string) (core.CheckinTask, error) {
	r, err := s.q.GetTask(context.Background(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return core.CheckinTask{}, ErrNotFound
	}
	if err != nil {
		return core.CheckinTask{}, fmt.Errorf("查询任务失败: %w", err)
	}
	return toCoreTask(r), nil
}

func (s *SQLite) SaveTask(t core.CheckinTask) error {
	if err := s.q.UpsertTask(context.Background(), toUpsertParams(t)); err != nil {
		return fmt.Errorf("保存任务失败: %w", err)
	}
	return nil
}

func (s *SQLite) DeleteTask(id string) error {
	if err := s.q.DeleteTask(context.Background(), id); err != nil {
		return fmt.Errorf("删除任务失败: %w", err)
	}
	return nil
}

func (s *SQLite) AppendLog(l core.RunLog) error {
	kind := string(l.Kind)
	if kind == "" {
		kind = string(core.EventSent)
	}
	err := s.q.AppendLog(context.Background(), sqlitedb.AppendLogParams{
		TaskID:    l.TaskID,
		AccountID: l.AccountID,
		At:        l.At,
		Kind:      kind,
		Ok:        boolToInt(l.OK),
		Message:   l.Message,
		Reply:     l.Reply,
		Err:       l.Err,
	})
	if err != nil {
		return fmt.Errorf("写日志失败: %w", err)
	}
	return nil
}

func (s *SQLite) Logs(taskID string) ([]core.RunLog, error) {
	rows, err := s.q.LogsByTask(context.Background(), taskID)
	if err != nil {
		return nil, fmt.Errorf("查询日志失败: %w", err)
	}
	out := make([]core.RunLog, 0, len(rows))
	for _, r := range rows {
		out = append(out, core.RunLog{
			TaskID: r.TaskID, At: r.At, Kind: core.RunEvent(r.Kind), OK: r.Ok != 0,
			Message: r.Message, Reply: r.Reply, Err: r.Err,
		})
	}
	return out, nil
}

func (s *SQLite) RecentLogs(accountID string, limit int) ([]core.LogEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	// 空账号 = 不过滤 (sqlc 解析器不接受 SQL 里的空串字面量, 分支放 Go 侧)。
	type logRow struct {
		TaskID  string
		At      int64
		Kind    string
		Ok      int64
		Message string
		Reply   string
		Err     string
		Title   sql.NullString
	}
	var rows []logRow
	if accountID == "" {
		rs, err := s.q.RecentLogs(context.Background(), int64(limit))
		if err != nil {
			return nil, fmt.Errorf("查询最近日志失败: %w", err)
		}
		for _, r := range rs {
			rows = append(rows, logRow(r))
		}
	} else {
		rs, err := s.q.RecentLogsByAccount(context.Background(), sqlitedb.RecentLogsByAccountParams{
			AccountID: accountID, MaxRows: int64(limit),
		})
		if err != nil {
			return nil, fmt.Errorf("按账号查询最近日志失败: %w", err)
		}
		for _, r := range rs {
			rows = append(rows, logRow(r))
		}
	}
	out := make([]core.LogEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, core.LogEntry{
			TaskID: r.TaskID, Title: r.Title.String, At: r.At, Kind: core.RunEvent(r.Kind), OK: r.Ok != 0,
			Message: r.Message, Reply: r.Reply, Err: r.Err,
		})
	}
	return out, nil
}

func (s *SQLite) DailyStats(accountID string, sinceUnix int64) ([]core.DayStat, error) {
	// "次数" 与 "成功" 用两条简单查询分别聚合 (sqlc 不支持单查询条件聚合), 在此按天合并。
	type dayCount struct {
		Day string
		N   int64
	}
	var runs, succ []dayCount
	if accountID == "" {
		rs, err := s.q.DailyRuns(context.Background(), sinceUnix)
		if err != nil {
			return nil, fmt.Errorf("聚合日志(次数)失败: %w", err)
		}
		for _, r := range rs {
			runs = append(runs, dayCount{r.Day, r.Total})
		}
		ss, err := s.q.DailySuccess(context.Background(), sinceUnix)
		if err != nil {
			return nil, fmt.Errorf("聚合日志(成功)失败: %w", err)
		}
		for _, r := range ss {
			succ = append(succ, dayCount{r.Day, r.Ok})
		}
	} else {
		rs, err := s.q.DailyRunsByAccount(context.Background(), sqlitedb.DailyRunsByAccountParams{
			Since: sinceUnix, AccountID: accountID,
		})
		if err != nil {
			return nil, fmt.Errorf("按账号聚合日志(次数)失败: %w", err)
		}
		for _, r := range rs {
			runs = append(runs, dayCount{r.Day, r.Total})
		}
		ss, err := s.q.DailySuccessByAccount(context.Background(), sqlitedb.DailySuccessByAccountParams{
			Since: sinceUnix, AccountID: accountID,
		})
		if err != nil {
			return nil, fmt.Errorf("按账号聚合日志(成功)失败: %w", err)
		}
		for _, r := range ss {
			succ = append(succ, dayCount{r.Day, r.Ok})
		}
	}
	okByDay := make(map[string]int, len(succ))
	for _, r := range succ {
		okByDay[r.Day] = int(r.N)
	}
	out := make([]core.DayStat, 0, len(runs))
	for _, r := range runs {
		out = append(out, core.DayStat{Date: r.Day, Total: int(r.N), OK: okByDay[r.Day]})
	}
	return out, nil
}

// ---- 多账号身份列表 (accounts 表) ----

func (s *SQLite) StoredAccounts() ([]core.StoredAccount, error) {
	rows, err := s.q.ListStoredAccounts(context.Background())
	if err != nil {
		return nil, fmt.Errorf("查询账号列表失败: %w", err)
	}
	out := make([]core.StoredAccount, 0, len(rows))
	for _, r := range rows {
		out = append(out, core.StoredAccount{
			ID: r.ID, Phone: r.Phone, DisplayName: r.DisplayName, CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

func (s *SQLite) SaveStoredAccount(a core.StoredAccount) error {
	err := s.q.UpsertStoredAccount(context.Background(), sqlitedb.UpsertStoredAccountParams{
		ID: a.ID, Phone: a.Phone, DisplayName: a.DisplayName, CreatedAt: a.CreatedAt,
	})
	if err != nil {
		return fmt.Errorf("保存账号失败: %w", err)
	}
	return nil
}

func (s *SQLite) DeleteStoredAccount(id string) error {
	if err := s.q.DeleteStoredAccount(context.Background(), id); err != nil {
		return fmt.Errorf("删除账号失败: %w", err)
	}
	return nil
}

// BackfillAccountID 把 account_id 仍为空的任务与日志归属到指定账号 (单账号→多账号迁移用)。
func (s *SQLite) BackfillAccountID(accountID string) error {
	if err := s.q.BackfillTasksAccount(context.Background(), accountID); err != nil {
		return fmt.Errorf("回填任务账号失败: %w", err)
	}
	if err := s.q.BackfillLogsAccount(context.Background(), accountID); err != nil {
		return fmt.Errorf("回填日志账号失败: %w", err)
	}
	return nil
}

// SeedIfEmpty 在库为空时写入示例数据 (开发期便利, 生产可不调用)。
func (s *SQLite) SeedIfEmpty() error {
	n, err := s.q.CountTasks(context.Background())
	if err != nil {
		return fmt.Errorf("统计任务失败: %w", err)
	}
	if n > 0 {
		return nil
	}
	for _, t := range seed() {
		if err := s.SaveTask(t); err != nil {
			return err
		}
	}
	return nil
}

// ---- 类型转换 (core ↔ sqlitedb) ----

func toCoreTask(r sqlitedb.Task) core.CheckinTask {
	var wd []int
	_ = json.Unmarshal([]byte(r.Weekdays), &wd)
	var words []string
	_ = json.Unmarshal([]byte(r.SuccessWords), &words)
	return core.CheckinTask{
		ID: r.ID, AccountID: r.AccountID, PeerID: r.PeerID, Title: r.Title, Username: r.Username,
		Kind: core.DialogKind(r.Kind), Members: int(r.Members), Status: core.Status(r.Status),
		Time: r.Time, Frequency: core.Frequency(r.Frequency), Weekdays: wd,
		TopicID: int(r.TopicID), TopicTitle: r.TopicTitle,
		LangCode: r.LangCode, Message: r.Message, JitterSeconds: int(r.JitterSeconds),
		Streak: int(r.Streak), Enabled: r.Enabled != 0, NextRunAt: r.NextRunAt,
		LastRunDate: r.LastRunDate,
		Verify:      r.Verify != 0, SuccessWords: words, LastSuccessDate: r.LastSuccessDate,
	}
}

func toUpsertParams(t core.CheckinTask) sqlitedb.UpsertTaskParams {
	wd := t.Weekdays
	if wd == nil {
		wd = []int{}
	}
	b, _ := json.Marshal(wd)
	words := t.SuccessWords
	if words == nil {
		words = []string{}
	}
	wb, _ := json.Marshal(words)
	return sqlitedb.UpsertTaskParams{
		ID: t.ID, AccountID: t.AccountID, PeerID: t.PeerID, Title: t.Title, Username: t.Username,
		Kind: string(t.Kind), Members: int64(t.Members), Status: string(t.Status),
		Time: t.Time, Frequency: string(t.Frequency), Weekdays: string(b),
		LangCode: t.LangCode, Message: t.Message, JitterSeconds: int64(t.JitterSeconds),
		Streak: int64(t.Streak), Enabled: boolToInt(t.Enabled), NextRunAt: t.NextRunAt,
		TopicID: int64(t.TopicID), TopicTitle: t.TopicTitle, LastRunDate: t.LastRunDate,
		Verify: boolToInt(t.Verify), SuccessWords: string(wb), LastSuccessDate: t.LastSuccessDate,
	}
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

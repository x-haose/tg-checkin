package storage

import (
	"path/filepath"
	"testing"

	"github.com/x-haose/tg-checkin/internal/core"
)

func newTestDB(t *testing.T) *SQLite {
	t.Helper()
	db, err := NewSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("NewSQLite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSQLite_MigratesAndStartsEmpty(t *testing.T) {
	db := newTestDB(t)

	tasks, err := db.Tasks()
	if err != nil {
		t.Fatalf("Tasks: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("期望空库, 实际 %d 条", len(tasks))
	}

	accs, err := db.StoredAccounts()
	if err != nil {
		t.Fatalf("StoredAccounts: %v", err)
	}
	if len(accs) != 0 {
		t.Fatalf("空库账号列表应为空, 实际 %d", len(accs))
	}
}

func TestSQLite_TaskRoundTrip(t *testing.T) {
	db := newTestDB(t)

	want := core.CheckinTask{
		ID: "t1", PeerID: 42, Title: "测试群", Username: "@t", Kind: core.KindGroup,
		Members: 100, Status: core.StatusWaiting, Time: "08:30", Frequency: core.FreqCustom,
		Weekdays: []int{1, 3, 5}, LangCode: "zh", Message: "/checkin", JitterSeconds: 60,
		Streak: 7, Enabled: true, NextRunAt: 1_700_000_000,
	}
	if err := db.SaveTask(want); err != nil {
		t.Fatalf("SaveTask: %v", err)
	}

	got, err := db.Task("t1")
	if err != nil {
		t.Fatalf("Task: %v", err)
	}
	if got.Title != want.Title || got.Time != want.Time || !got.Enabled {
		t.Fatalf("标量字段未往返: %+v", got)
	}
	if len(got.Weekdays) != 3 || got.Weekdays[2] != 5 {
		t.Fatalf("weekdays JSON 未往返: %v", got.Weekdays)
	}

	// 更新 (upsert) 应保留单条且更新字段
	want.Streak = 8
	want.Status = core.StatusDone
	if err := db.SaveTask(want); err != nil {
		t.Fatalf("SaveTask update: %v", err)
	}
	all, _ := db.Tasks()
	if len(all) != 1 {
		t.Fatalf("upsert 后应仍为 1 条, 实际 %d", len(all))
	}
	if all[0].Streak != 8 || all[0].Status != core.StatusDone {
		t.Fatalf("upsert 未更新字段: %+v", all[0])
	}
}

func TestSQLite_Logs(t *testing.T) {
	db := newTestDB(t)

	_ = db.AppendLog(core.RunLog{TaskID: "t1", At: 1, OK: true, Message: "/c"})
	_ = db.AppendLog(core.RunLog{TaskID: "t1", At: 2, OK: false, Err: "timeout"})
	_ = db.AppendLog(core.RunLog{TaskID: "other", At: 3, OK: true})

	logs, err := db.Logs("t1")
	if err != nil {
		t.Fatalf("Logs: %v", err)
	}
	if len(logs) != 2 {
		t.Fatalf("t1 应有 2 条日志, 实际 %d", len(logs))
	}
	if logs[0].At != 2 { // 最近在前
		t.Fatalf("日志应按时间倒序, 实际首条 At=%d", logs[0].At)
	}
}

func TestSQLite_StoredAccountRoundTrip(t *testing.T) {
	db := newTestDB(t)

	a := core.StoredAccount{ID: "uuid-a", Phone: "+86", DisplayName: "海色", CreatedAt: 100}
	if err := db.SaveStoredAccount(a); err != nil {
		t.Fatalf("SaveStoredAccount: %v", err)
	}
	// upsert 更新显示名, 不改 created_at
	a.DisplayName = "昊色"
	if err := db.SaveStoredAccount(a); err != nil {
		t.Fatalf("SaveStoredAccount upsert: %v", err)
	}
	accs, err := db.StoredAccounts()
	if err != nil {
		t.Fatalf("StoredAccounts: %v", err)
	}
	if len(accs) != 1 || accs[0].DisplayName != "昊色" || accs[0].CreatedAt != 100 {
		t.Fatalf("账号未正确往返: %+v", accs)
	}
	if err := db.DeleteStoredAccount("uuid-a"); err != nil {
		t.Fatalf("DeleteStoredAccount: %v", err)
	}
	accs, _ = db.StoredAccounts()
	if len(accs) != 0 {
		t.Fatalf("删除后应为空, 实际 %d", len(accs))
	}
}

func TestSQLite_AccountScoping(t *testing.T) {
	db := newTestDB(t)

	mk := func(id, acct string) core.CheckinTask {
		return core.CheckinTask{
			ID: id, AccountID: acct, PeerID: 1, Title: "t", Kind: core.KindGroup,
			Status: core.StatusWaiting, Time: "08:00", Frequency: core.FreqDaily,
			Message: "/c", Enabled: true,
		}
	}
	_ = db.SaveTask(mk("a1", "acct-a"))
	_ = db.SaveTask(mk("a2", "acct-a"))
	_ = db.SaveTask(mk("b1", "acct-b"))

	got, err := db.TasksByAccount("acct-a")
	if err != nil {
		t.Fatalf("TasksByAccount: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("acct-a 应有 2 条任务, 实际 %d", len(got))
	}

	_ = db.AppendLog(core.RunLog{TaskID: "a1", AccountID: "acct-a", At: 1, OK: true})
	_ = db.AppendLog(core.RunLog{TaskID: "b1", AccountID: "acct-b", At: 2, OK: true})
	_ = db.AppendLog(core.RunLog{TaskID: "b1", AccountID: "acct-b", At: 3, OK: false})

	all, _ := db.RecentLogs("", 10)
	if len(all) != 3 {
		t.Fatalf("空账号应返回全部 3 条, 实际 %d", len(all))
	}
	onlyB, _ := db.RecentLogs("acct-b", 10)
	if len(onlyB) != 2 {
		t.Fatalf("acct-b 应有 2 条日志, 实际 %d", len(onlyB))
	}

	statsAll, _ := db.DailyStats("", 0)
	statsB, _ := db.DailyStats("acct-b", 0)
	if len(statsAll) == 0 || len(statsB) == 0 {
		t.Fatalf("聚合不应为空: all=%v b=%v", statsAll, statsB)
	}
	if statsB[0].Total != 2 || statsB[0].OK != 1 {
		t.Fatalf("acct-b 聚合应为 total=2 ok=1, 实际 %+v", statsB[0])
	}

	if err := db.DeleteTasksByAccount("acct-a"); err != nil {
		t.Fatalf("DeleteTasksByAccount: %v", err)
	}
	rest, _ := db.Tasks()
	if len(rest) != 1 || rest[0].ID != "b1" {
		t.Fatalf("删除 acct-a 后应只剩 b1, 实际 %+v", rest)
	}
}

func TestSQLite_SeedIfEmpty(t *testing.T) {
	db := newTestDB(t)
	if err := db.SeedIfEmpty(); err != nil {
		t.Fatalf("SeedIfEmpty: %v", err)
	}
	tasks, _ := db.Tasks()
	if len(tasks) == 0 {
		t.Fatal("SeedIfEmpty 后应有示例数据")
	}
	// 再次调用不应重复插入
	n := len(tasks)
	if err := db.SeedIfEmpty(); err != nil {
		t.Fatalf("SeedIfEmpty 二次: %v", err)
	}
	tasks2, _ := db.Tasks()
	if len(tasks2) != n {
		t.Fatalf("SeedIfEmpty 应幂等, 由 %d 变 %d", n, len(tasks2))
	}
}

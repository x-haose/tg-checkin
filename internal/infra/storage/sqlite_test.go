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

	acc, err := db.Account()
	if err != nil {
		t.Fatalf("Account: %v", err)
	}
	if acc.Stage != core.StageLoggedOut {
		t.Fatalf("空库账号应为 logged_out, 实际 %q", acc.Stage)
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

func TestSQLite_LogsAndAccount(t *testing.T) {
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

	acc := core.Account{Stage: core.StageAuthorized, UserID: 9, Phone: "+86", DisplayName: "海色"}
	if err := db.SaveAccount(acc); err != nil {
		t.Fatalf("SaveAccount: %v", err)
	}
	got, _ := db.Account()
	if got.Stage != core.StageAuthorized || got.DisplayName != "海色" {
		t.Fatalf("账号未往返: %+v", got)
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

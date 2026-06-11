package storage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/x-haose/tg-checkin/internal/core"
)

func TestMigrateToAccountsLayout(t *testing.T) {
	dataDir := t.TempDir()
	db, err := NewSQLite(filepath.Join(dataDir, "tg-checkin.db"))
	if err != nil {
		t.Fatalf("NewSQLite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// 构造旧单账号布局: 根目录散落 session/peers + avatars 目录, 任务无账号归属。
	mustWrite := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dataDir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("session.json", `{"k":"v"}`)
	mustWrite("peers.json", `[]`)
	if err := os.MkdirAll(filepath.Join(dataDir, "avatars"), 0o700); err != nil {
		t.Fatal(err)
	}
	mustWrite(filepath.Join("avatars", "1.jpg"), "jpg")
	_ = db.SaveTask(core.CheckinTask{
		ID: "t1", PeerID: 1, Title: "旧任务", Kind: core.KindGroup,
		Status: core.StatusWaiting, Time: "08:00", Frequency: core.FreqDaily,
		Message: "/c", Enabled: true,
	})
	_ = db.AppendLog(core.RunLog{TaskID: "t1", At: 1, OK: true})

	id, migrated, err := MigrateToAccountsLayout(dataDir, db)
	if err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	if !migrated || id == "" {
		t.Fatalf("应执行迁移并返回账号 ID, 实际 migrated=%v id=%q", migrated, id)
	}

	// 文件应搬进账号目录, 根目录不再有旧文件。
	accDir := filepath.Join(dataDir, "accounts", id)
	for _, name := range []string{"session.json", "peers.json", filepath.Join("avatars", "1.jpg")} {
		if _, err := os.Stat(filepath.Join(accDir, name)); err != nil {
			t.Errorf("%s 应已迁入账号目录: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(dataDir, name)); !os.IsNotExist(err) {
			t.Errorf("根目录不应再有 %s", name)
		}
	}

	// 身份入库 + 任务/日志回填。
	accs, _ := db.StoredAccounts()
	if len(accs) != 1 || accs[0].ID != id {
		t.Fatalf("账号应已入库: %+v", accs)
	}
	tasks, _ := db.TasksByAccount(id)
	if len(tasks) != 1 {
		t.Fatalf("任务应已回填账号, 实际 %d 条", len(tasks))
	}
	logs, _ := db.RecentLogs(id, 10)
	if len(logs) != 1 {
		t.Fatalf("日志应已回填账号, 实际 %d 条", len(logs))
	}

	// 幂等: 第二次调用应为 no-op。
	id2, migrated2, err := MigrateToAccountsLayout(dataDir, db)
	if err != nil {
		t.Fatalf("二次迁移失败: %v", err)
	}
	if migrated2 || id2 != "" {
		t.Fatalf("二次调用应为 no-op, 实际 migrated=%v id=%q", migrated2, id2)
	}
	accs, _ = db.StoredAccounts()
	if len(accs) != 1 {
		t.Fatalf("二次调用不应新增账号, 实际 %d 个", len(accs))
	}
}

func TestMigrateToAccountsLayout_FreshInstall(t *testing.T) {
	dataDir := t.TempDir()
	db, err := NewSQLite(filepath.Join(dataDir, "tg-checkin.db"))
	if err != nil {
		t.Fatalf("NewSQLite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	id, migrated, err := MigrateToAccountsLayout(dataDir, db)
	if err != nil || migrated || id != "" {
		t.Fatalf("全新安装应为 no-op: id=%q migrated=%v err=%v", id, migrated, err)
	}
}

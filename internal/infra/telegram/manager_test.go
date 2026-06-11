package telegram

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/x-haose/tg-checkin/internal/core"
)

// newTestManager 返回注入了 Stub 工厂的 Manager (不真连 Telegram)。
func newTestManager(t *testing.T) (*Manager, *int) {
	t.Helper()
	m := NewManager(context.Background(), filepath.Join(t.TempDir(), "accounts"), 1, "hash", "")
	created := 0
	m.newClient = func(sessionPath string) core.TgClient {
		created++
		return NewStub()
	}
	return m, &created
}

func TestManager_OpenIsIdempotent(t *testing.T) {
	m, created := newTestManager(t)

	c1, err := m.Open("acct-a")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	c2, err := m.Open("acct-a")
	if err != nil {
		t.Fatalf("Open 二次: %v", err)
	}
	if c1 != c2 || *created != 1 {
		t.Fatalf("同账号应复用客户端: created=%d", *created)
	}
	if _, err := os.Stat(m.AccountDir("acct-a")); err != nil {
		t.Fatalf("账号目录应已创建: %v", err)
	}

	if _, ok := m.Get("acct-a"); !ok {
		t.Fatal("Get 应命中")
	}
	if _, ok := m.Resolve("nope"); ok {
		t.Fatal("未打开的账号不应命中")
	}
	if ids := m.IDs(); len(ids) != 1 || ids[0] != "acct-a" {
		t.Fatalf("IDs 应为 [acct-a], 实际 %v", ids)
	}
}

func TestManager_RemoveDeletesData(t *testing.T) {
	m, _ := newTestManager(t)
	_, _ = m.Open("acct-a")
	dir := m.AccountDir("acct-a")
	if err := os.WriteFile(filepath.Join(dir, "session.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := m.Remove("acct-a", true); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, ok := m.Get("acct-a"); ok {
		t.Fatal("移除后不应再命中")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("deleteData 应删除账号目录")
	}
}

func TestManager_IncomingHandlerRoutesAccountID(t *testing.T) {
	m, _ := newTestManager(t)
	got := make(chan string, 2)
	m.SetIncomingHandler(func(accountID string, ev core.IncomingMessage) {
		got <- accountID + ":" + ev.Text
	})

	ca, _ := m.Open("acct-a")
	cb, _ := m.Open("acct-b")
	ca.(*Stub).EmitIncoming(core.IncomingMessage{Text: "hi"})
	cb.(*Stub).EmitIncoming(core.IncomingMessage{Text: "yo"})

	seen := map[string]bool{<-got: true, <-got: true}
	if !seen["acct-a:hi"] || !seen["acct-b:yo"] {
		t.Fatalf("回调应带正确账号上下文: %v", seen)
	}
}

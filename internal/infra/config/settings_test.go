package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/x-haose/tg-checkin/internal/core"
)

func TestFileSettingsStore_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := NewFileSettingsStore(path)

	// 文件不存在 → 零值 (跟随系统), 不报错。
	got, err := s.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings(不存在) err=%v", err)
	}
	if got.Lang != "" {
		t.Fatalf("GetSettings(不存在) Lang=%q, want 空", got.Lang)
	}

	// 保存后读回一致。
	if err := s.SaveSettings(core.AppSettings{Lang: "en"}); err != nil {
		t.Fatalf("SaveSettings err=%v", err)
	}
	got, err = s.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings err=%v", err)
	}
	if got.Lang != "en" {
		t.Fatalf("Lang=%q, want en", got.Lang)
	}
}

func TestFileSettingsStore_CorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewFileSettingsStore(path).GetSettings(); err == nil {
		t.Fatal("损坏文件应返回错误")
	}
}

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/x-haose/tg-checkin/internal/core"
)

// FileSettingsStore 把应用级界面偏好存到一个 JSON 文件, 实现 core.SettingsStore。
type FileSettingsStore struct {
	path string
}

// NewFileSettingsStore 创建文件设置存储。
func NewFileSettingsStore(path string) *FileSettingsStore {
	return &FileSettingsStore{path: path}
}

func (s *FileSettingsStore) GetSettings() (core.AppSettings, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return core.AppSettings{}, nil // 没配过 = 全部默认 (语言跟随系统)
	}
	if err != nil {
		return core.AppSettings{}, fmt.Errorf("读取应用设置失败: %w", err)
	}
	var c core.AppSettings
	if err := json.Unmarshal(b, &c); err != nil {
		return core.AppSettings{}, fmt.Errorf("解析应用设置失败: %w", err)
	}
	return c, nil
}

func (s *FileSettingsStore) SaveSettings(c core.AppSettings) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化应用设置失败: %w", err)
	}
	if err := os.WriteFile(s.path, b, 0o600); err != nil {
		return fmt.Errorf("写入应用设置失败: %w", err)
	}
	return nil
}

var _ core.SettingsStore = (*FileSettingsStore)(nil)

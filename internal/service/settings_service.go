package service

import (
	"fmt"

	"github.com/x-haose/tg-checkin/internal/core"
)

// SettingsService 暴露应用级界面偏好 (语言等) 的读取与保存。
type SettingsService struct {
	store core.SettingsStore
}

// NewSettingsService 构造 SettingsService。
func NewSettingsService(store core.SettingsStore) *SettingsService {
	return &SettingsService{store: store}
}

// Get 返回当前应用设置。
func (s *SettingsService) Get() (core.AppSettings, error) {
	return s.store.GetSettings()
}

// Save 校验并持久化应用设置。
func (s *SettingsService) Save(cfg core.AppSettings) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := s.store.SaveSettings(cfg); err != nil {
		return fmt.Errorf("保存应用设置失败: %w", err)
	}
	return nil
}

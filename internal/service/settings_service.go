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
	// 读-改-写合并: 本服务只拥有界面偏好 (语言), 不得覆盖 CurrentAccountID
	// 等由其它写入方管理的字段 (前端旧 bindings 不带该字段, 整体覆盖会清掉账号选择)。
	existing, err := s.store.GetSettings()
	if err != nil {
		return fmt.Errorf("读取应用设置失败: %w", err)
	}
	existing.Lang = cfg.Lang
	if err := s.store.SaveSettings(existing); err != nil {
		return fmt.Errorf("保存应用设置失败: %w", err)
	}
	return nil
}

package core

import "fmt"

// AppSettings 应用级界面偏好 (语言等), 与代理/凭据同级的全局配置。
type AppSettings struct {
	// Lang 界面语言: "zh" / "en"; 空 = 跟随系统 (用户从未显式选择)。
	Lang string `json:"lang"`
}

// Validate 校验设置合法性。
func (s AppSettings) Validate() error {
	switch s.Lang {
	case "", "zh", "en":
		return nil
	}
	return fmt.Errorf("不支持的界面语言: %q", s.Lang)
}

// SettingsStore 持久化应用设置的端口。
type SettingsStore interface {
	GetSettings() (AppSettings, error)
	SaveSettings(AppSettings) error
}

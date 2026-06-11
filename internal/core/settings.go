package core

import "fmt"

// AppSettings 应用级界面偏好 (语言等), 与代理/凭据同级的全局配置。
type AppSettings struct {
	// Lang 界面语言: "zh" / "en"; 空 = 跟随系统 (用户从未显式选择)。
	Lang string `json:"lang"`
	// CurrentAccountID 当前选中账号 (accounts 表 ID); 空/失效时回落账号列表首个。
	// 注意: 各写入方必须读-改-写合并, 不能整体覆盖 (语言保存不应清掉账号选择, 反之亦然)。
	CurrentAccountID string `json:"currentAccountId"`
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

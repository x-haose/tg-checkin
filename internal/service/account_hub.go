package service

import (
	"fmt"
	"sync"

	"github.com/x-haose/tg-checkin/internal/core"
	"github.com/x-haose/tg-checkin/internal/infra/telegram"
)

// AccountHub 持有"当前账号"上下文: UI 是工作区视角 (任务/会话/头像只看当前账号),
// 各服务经 Hub 取当前账号 ID 与客户端。切换持久化到 settings.json (重启保持)。
// 注意: 调度器不经 Hub —— 它按任务的 AccountID 路由, 与 UI 在看哪个账号无关。
type AccountHub struct {
	mu       sync.RWMutex
	id       string
	manager  *telegram.Manager
	settings core.SettingsStore
}

// NewAccountHub 构造 Hub (initialID 由 main 解析: settings 里的选择, 失效则账号表首个)。
func NewAccountHub(manager *telegram.Manager, settings core.SettingsStore, initialID string) *AccountHub {
	return &AccountHub{manager: manager, settings: settings, id: initialID}
}

// ID 返回当前账号 ID。
func (h *AccountHub) ID() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.id
}

// Client 返回当前账号的 TG 客户端。
func (h *AccountHub) Client() (core.TgClient, error) {
	h.mu.RLock()
	id := h.id
	h.mu.RUnlock()
	c, ok := h.manager.Get(id)
	if !ok {
		return nil, fmt.Errorf("当前账号客户端不可用 (account=%s)", id)
	}
	return c, nil
}

// Set 切换当前账号并持久化 (读-改-写合并, 不动语言等其它设置)。
func (h *AccountHub) Set(id string) error {
	if _, ok := h.manager.Get(id); !ok {
		return fmt.Errorf("账号客户端未打开 (account=%s)", id)
	}
	h.mu.Lock()
	h.id = id
	h.mu.Unlock()
	cfg, err := h.settings.GetSettings()
	if err != nil {
		return fmt.Errorf("读取设置失败: %w", err)
	}
	cfg.CurrentAccountID = id
	if err := h.settings.SaveSettings(cfg); err != nil {
		return fmt.Errorf("持久化当前账号失败: %w", err)
	}
	return nil
}

package telegram

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/x-haose/tg-checkin/internal/core"
)

// Manager 持有多账号的 TG 客户端, 全部同时在线 (多账号设计: UI 切换只换视角,
// 调度器跨账号自动签到)。每个账号一个数据目录 accounts/<id>/, 客户端的
// session/peers/dialogs/avatars 由 GoTD 按 session 路径所在目录天然隔离。
type Manager struct {
	appCtx   context.Context
	baseDir  string // <配置目录>/accounts
	appID    int
	appHash  string
	proxyURL string

	mu      sync.RWMutex
	clients map[string]core.TgClient

	emitter    func(name string, data ...any)
	onIncoming func(accountID string, ev core.IncomingMessage)

	// newClient 可注入 (测试用 fake); 默认创建真实 GoTD。
	newClient func(sessionPath string) core.TgClient
}

// NewManager 构造多账号客户端管理器。baseDir 是 accounts 根目录。
func NewManager(ctx context.Context, baseDir string, appID int, appHash, proxyURL string) *Manager {
	m := &Manager{
		appCtx:   ctx,
		baseDir:  baseDir,
		appID:    appID,
		appHash:  appHash,
		proxyURL: proxyURL,
		clients:  map[string]core.TgClient{},
	}
	m.newClient = func(sessionPath string) core.TgClient {
		return NewGoTD(ctx, m.appID, m.appHash, sessionPath, m.proxyURL)
	}
	return m
}

// AccountDir 返回某账号的数据目录路径 (不保证存在)。
func (m *Manager) AccountDir(accountID string) string {
	return filepath.Join(m.baseDir, accountID)
}

// Open 为账号创建 (或返回已有的) 客户端并启动连接。目录不存在则创建。
func (m *Manager) Open(accountID string) (core.TgClient, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.clients[accountID]; ok {
		return c, nil
	}
	dir := filepath.Join(m.baseDir, accountID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建账号目录失败: %w", err)
	}
	c := m.newClient(filepath.Join(dir, "session.json"))
	if g, ok := c.(*GoTD); ok && m.emitter != nil {
		g.SetEmitter(m.emitter)
	}
	if m.onIncoming != nil {
		id := accountID
		c.SubscribeMessages(func(ev core.IncomingMessage) { m.onIncoming(id, ev) })
	}
	m.clients[accountID] = c
	return c, nil
}

// Get 返回某账号的客户端 (未 Open 过则 ok=false)。
func (m *Manager) Get(accountID string) (core.TgClient, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.clients[accountID]
	return c, ok
}

// Resolve 实现调度器的账号路由端口 (core.TgResolver)。
func (m *Manager) Resolve(accountID string) (core.TgClient, bool) {
	return m.Get(accountID)
}

// IDs 返回当前已打开客户端的账号 ID 列表。
func (m *Manager) IDs() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]string, 0, len(m.clients))
	for id := range m.clients {
		out = append(out, id)
	}
	return out
}

// Remove 关停并移除某账号的客户端; deleteData 时连同其数据目录一起删除。
// 调用方负责先 Logout (撤销 TG 侧授权) 与清理 DB (任务/日志/账号记录)。
func (m *Manager) Remove(accountID string, deleteData bool) error {
	m.mu.Lock()
	c, ok := m.clients[accountID]
	delete(m.clients, accountID)
	m.mu.Unlock()
	if ok {
		if g, isReal := c.(*GoTD); isReal {
			g.Close()
		}
	}
	if deleteData {
		if err := os.RemoveAll(filepath.Join(m.baseDir, accountID)); err != nil {
			return fmt.Errorf("删除账号数据目录失败: %w", err)
		}
	}
	return nil
}

// SetEmitter 设置前端事件发射器 (广播到现有客户端, 并记住给后续 Open 的)。
func (m *Manager) SetEmitter(fn func(name string, data ...any)) {
	m.mu.Lock()
	m.emitter = fn
	clients := make([]core.TgClient, 0, len(m.clients))
	for _, c := range m.clients {
		clients = append(clients, c)
	}
	m.mu.Unlock()
	for _, c := range clients {
		if g, ok := c.(*GoTD); ok {
			g.SetEmitter(fn)
		}
	}
}

// SetIncomingHandler 设置跨账号的新消息回调 (调度器回执验证用)。
// 对现有客户端立即订阅, 后续 Open 的客户端自动订阅。
func (m *Manager) SetIncomingHandler(fn func(accountID string, ev core.IncomingMessage)) {
	m.mu.Lock()
	m.onIncoming = fn
	type pair struct {
		id string
		c  core.TgClient
	}
	pairs := make([]pair, 0, len(m.clients))
	for id, c := range m.clients {
		pairs = append(pairs, pair{id, c})
	}
	m.mu.Unlock()
	for _, p := range pairs {
		id := p.id
		p.c.SubscribeMessages(func(ev core.IncomingMessage) { fn(id, ev) })
	}
}

// SetProxy 广播代理变更到全部客户端 (代理是应用级设置)。返回首个失败。
func (m *Manager) SetProxy(ctx context.Context, proxyURL string) error {
	m.mu.Lock()
	m.proxyURL = proxyURL
	clients := make([]core.TgClient, 0, len(m.clients))
	for _, c := range m.clients {
		clients = append(clients, c)
	}
	m.mu.Unlock()
	var first error
	for _, c := range clients {
		if err := c.SetProxy(ctx, proxyURL); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// SetCredentials 广播 API 凭据变更到全部客户端 (凭据是应用级设置)。返回首个失败。
func (m *Manager) SetCredentials(ctx context.Context, appID int, appHash string) error {
	m.mu.Lock()
	m.appID, m.appHash = appID, appHash
	clients := make([]core.TgClient, 0, len(m.clients))
	for _, c := range m.clients {
		clients = append(clients, c)
	}
	m.mu.Unlock()
	var first error
	for _, c := range clients {
		if err := c.SetCredentials(ctx, appID, appHash); err != nil && first == nil {
			first = err
		}
	}
	return first
}

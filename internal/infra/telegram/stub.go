// Package telegram 提供 core.TgClient 的实现。
//
// 当前为桩 (Stub): 返回固定数据、模拟登录流程, 让整条链路在没有真实
// gotd/td 接入前即可跑通。后续新增 gotd.go 实现真实客户端 (api_id/api_hash、
// MTProto session 持久化), main.go 切换构造函数即可, 其它层不动。
package telegram

import (
	"context"
	"sync"

	"github.com/x-haose/tg-checkin/internal/core"
)

// Stub 是 core.TgClient 的假实现, 仅用于开发联调。
type Stub struct {
	mu        sync.Mutex
	account   core.Account
	onMessage func(core.IncomingMessage)
}

// NewStub 创建一个未登录的桩客户端。
func NewStub() *Stub {
	return &Stub{account: core.Account{Stage: core.StageLoggedOut}}
}

func (s *Stub) Account(ctx context.Context) (core.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.account, nil
}

func (s *Stub) StartLogin(ctx context.Context, phone string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.account = core.Account{Stage: core.StageNeedCode, Phone: phone}
	return nil
}

func (s *Stub) SubmitCode(ctx context.Context, code string) (core.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// 桩: 任意验证码直接登录成功 (真实实现里此处可能转入两步验证)。
	s.account.Stage = core.StageAuthorized
	s.account.UserID = 10000
	s.account.DisplayName = "海色"
	return s.account, nil
}

func (s *Stub) SubmitPassword(ctx context.Context, password string) (core.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.account.Stage = core.StageAuthorized
	return s.account, nil
}

func (s *Stub) Logout(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.account = core.Account{Stage: core.StageLoggedOut}
	return nil
}

func (s *Stub) Dialogs(ctx context.Context) ([]core.Dialog, error) {
	return []core.Dialog{
		{PeerID: 100001, Title: "Crypto Daily 中文社区", Username: "@cryptodaily_cn", Kind: core.KindGroup, Members: 28401},
		{PeerID: 100002, Title: "Web3 Gaming Guild", Username: "@web3guild", Kind: core.KindGroup, Members: 12044},
		{PeerID: 100003, Title: "NFT Alpha Calls", Username: "@nftalpha", Kind: core.KindGroup, Members: 8800},
		{PeerID: 100005, Title: "DailyGM Bot", Username: "@dailygmbot", Kind: core.KindBot, Members: 0},
	}, nil
}

func (s *Stub) RefreshDialogs(ctx context.Context) ([]core.Dialog, error) {
	return s.Dialogs(ctx)
}

func (s *Stub) Folders(ctx context.Context) ([]core.Folder, error) {
	return []core.Folder{{ID: 1, Title: "玄学"}, {ID: 2, Title: "深圳"}}, nil
}

func (s *Stub) Topics(ctx context.Context, peerID int64) ([]core.Topic, error) {
	return []core.Topic{{ID: 1, Title: "General"}, {ID: 2, Title: "公告"}}, nil
}

func (s *Stub) ResolvePeer(ctx context.Context, username string) (core.Dialog, error) {
	return core.Dialog{PeerID: 999, Title: username, Username: "@" + username, Kind: core.KindBot}, nil
}

func (s *Stub) SendMessage(ctx context.Context, peerID int64, topicID int, text string) error {
	// 桩: 假装发送成功。真实实现调用 messages.sendMessage。
	return nil
}

func (s *Stub) SubscribeMessages(fn func(core.IncomingMessage)) {
	// 桩: 记住回调, 供测试用 EmitIncoming 注入消息。
	s.onMessage = fn
}

// EmitIncoming 触发一条模拟的对端新消息 (测试用)。
func (s *Stub) EmitIncoming(ev core.IncomingMessage) {
	if s.onMessage != nil {
		s.onMessage(ev)
	}
}

func (s *Stub) RecentIncoming(ctx context.Context, peerID int64, sinceUnix int64) ([]core.IncomingMessage, error) {
	// 桩: 无历史回执。
	return nil, nil
}

func (s *Stub) SetProxy(ctx context.Context, proxyURL string) error {
	return nil // 桩无需代理
}

func (s *Stub) SetCredentials(ctx context.Context, appID int, appHash string) error {
	return nil // 桩无需凭据
}

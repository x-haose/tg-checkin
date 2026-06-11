package core

import "context"

// IncomingMessage 是某会话收到的一条对端 (非自己) 新消息, 用于回执验证。
type IncomingMessage struct {
	PeerID int64
	Text   string
	Date   int64 // Unix 秒
}

// Repository 是持久化端口。infra/storage 提供实现 (内存 → 后续 SQLite)。
// 账号过滤约定: accountID 传空串 = 不过滤 (单账号兼容期 / 调度器全局视角)。
type Repository interface {
	Tasks() ([]CheckinTask, error)
	TasksByAccount(accountID string) ([]CheckinTask, error)
	Task(id string) (CheckinTask, error)
	SaveTask(t CheckinTask) error
	DeleteTask(id string) error
	DeleteTasksByAccount(accountID string) error

	AppendLog(l RunLog) error
	Logs(taskID string) ([]RunLog, error)
	// RecentLogs 返回最近 limit 条执行记录 (跨任务, 带任务标题, 最近在前)。
	RecentLogs(accountID string, limit int) ([]LogEntry, error)
	// DailyStats 返回 sinceUnix 之后按天聚合的执行统计。
	DailyStats(accountID string, sinceUnix int64) ([]DayStat, error)

	// 多账号身份列表 (accounts 表)。登录态不入库, 一律实时探测 TG 客户端。
	StoredAccounts() ([]StoredAccount, error)
	SaveStoredAccount(a StoredAccount) error
	DeleteStoredAccount(id string) error
}

// TgResolver 按账号取 TG 客户端 (多账号路由端口, telegram.Manager 实现)。
// 调度器经它把每个任务的签到路由到任务所属账号的客户端。
type TgResolver interface {
	Resolve(accountID string) (TgClient, bool)
}

// SingleResolver 把单个客户端包装成对任意账号都返回它的 TgResolver (单客户端场景/测试)。
type SingleResolver struct{ Client TgClient }

// Resolve 恒返回内嵌客户端。
func (r SingleResolver) Resolve(string) (TgClient, bool) { return r.Client, true }

// TgClient 是 Telegram 端口。infra/telegram 提供实现 (桩 → 后续 gotd/td)。
// 登录是分阶段的: StartLogin → SubmitCode → (可选) SubmitPassword。
type TgClient interface {
	Account(ctx context.Context) (Account, error)

	StartLogin(ctx context.Context, phone string) error
	SubmitCode(ctx context.Context, code string) (Account, error)
	SubmitPassword(ctx context.Context, password string) (Account, error)
	Logout(ctx context.Context) error

	Dialogs(ctx context.Context) ([]Dialog, error)
	// RefreshDialogs 强制绕过缓存重新拉取会话列表 (中途建群/进群后主动同步)。
	RefreshDialogs(ctx context.Context) ([]Dialog, error)
	Folders(ctx context.Context) ([]Folder, error)
	Topics(ctx context.Context, peerID int64) ([]Topic, error)
	// ResolvePeer 按 @username 解析任意机器人/频道/群 (不依赖最近会话列表)。
	ResolvePeer(ctx context.Context, username string) (Dialog, error)
	// SendMessage 发送签到内容; topicID>0 时精确发到 forum 群的该话题。
	SendMessage(ctx context.Context, peerID int64, topicID int, text string) error
	// SubscribeMessages 注册一个回调, 收到任意会话的对端 (非自己) 新消息时调用。
	// 用于回执验证: 调度器据此把 "已发送" 的签到异步升级为 "签到成功"。整个客户端只订阅一次。
	SubscribeMessages(fn func(IncomingMessage))
	// RecentIncoming 拉取某会话在 sinceUnix 之后对端 (非自己) 的新消息 (启动补查漏掉的回执用)。
	RecentIncoming(ctx context.Context, peerID int64, sinceUnix int64) ([]IncomingMessage, error)

	// SetProxy 在运行时切换代理 (空串 = 直连) 并重连。
	SetProxy(ctx context.Context, proxyURL string) error
	// SetCredentials 在运行时切换 app_id/api_hash 并用新凭据重连。
	SetCredentials(ctx context.Context, appID int, appHash string) error
}

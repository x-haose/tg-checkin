package core

// DialogKind 区分一个会话是群组、频道还是机器人。
type DialogKind string

const (
	KindGroup   DialogKind = "group"
	KindChannel DialogKind = "channel"
	KindBot     DialogKind = "bot"
)

// Dialog 是用户 TG 账号下的一个会话 (可作为签到目标)。
type Dialog struct {
	PeerID    int64      `json:"peerId"`
	Title     string     `json:"title"`
	Username  string     `json:"username"`
	Kind      DialogKind `json:"kind"`
	Members   int        `json:"members"`
	IsForum   bool       `json:"isForum"`   // 是否开启了话题 (forum)
	FolderIDs []int      `json:"folderIds"` // 所属 Telegram 文件夹 ID
	// 头像不在此返回: 前端按需经 /avatars/{peerId} 端点加载 (见 GoTD.AvatarBytes)。
}

// Folder 是 Telegram 的聊天文件夹 (dialog filter)。
type Folder struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

// Topic 是 forum 群里的一个话题。
type Topic struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

// LoginStage 描述登录流程当前所处的阶段, 用于驱动前端的登录向导。
type LoginStage string

const (
	StageLoggedOut    LoginStage = "logged_out"    // 未登录
	StageNeedCode     LoginStage = "need_code"     // 已发送验证码, 等待输入
	StageNeedPassword LoginStage = "need_password" // 开启了两步验证, 等待密码
	StageAuthorized   LoginStage = "authorized"    // 已登录
)

// Account 是当前登录的 TG 账号状态。
type Account struct {
	Stage       LoginStage `json:"stage"`
	UserID      int64      `json:"userId"`
	Phone       string     `json:"phone"`
	DisplayName string     `json:"displayName"`
}

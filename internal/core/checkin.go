// Package core 是应用核心: 领域类型、端口接口与调度引擎。
// 它不依赖任何外部基础设施 (TG SDK、数据库、Wails),
// 基础设施在 internal/infra 中实现 core 声明的端口接口。
package core

import (
	"errors"
	"fmt"
	"strings"
)

// Status 是一个签到任务的当前状态。
type Status string

const (
	StatusWaiting  Status = "waiting"  // 今日尚未执行
	StatusRunning  Status = "running"  // 正在执行签到 (发送中)
	StatusAwaiting Status = "awaiting" // 已发送, 开了回执验证但尚未命中成功词 (等机器人回复, 事件监听异步升级)
	StatusDone     Status = "done"     // 今日已成功签到 (验证关=发送即成功; 验证开=回执命中)
	StatusFailed   Status = "failed"   // 最近一次执行失败 (发送失败)
	StatusPaused   Status = "paused"   // 已被用户暂停
)

// Frequency 是签到的重复频率。
type Frequency string

const (
	FreqDaily    Frequency = "daily"    // 每天
	FreqWeekdays Frequency = "weekdays" // 工作日 (周一至周五)
	FreqCustom   Frequency = "custom"   // 自定义星期 (见 Weekdays)
)

// CheckinTask 是一个会话 (群组/机器人) 的定时签到配置。
// json tag 决定 Wails 生成给前端的字段名。
type CheckinTask struct {
	ID        string     `json:"id"`
	AccountID string     `json:"accountId"` // 所属账号 (accounts 表 UUID; 旧数据迁移前为空串)
	PeerID    int64      `json:"peerId"`    // TG 会话/对端 ID
	Title     string     `json:"title"`     // 群组或机器人名称
	Username  string     `json:"username"`  // @username (可为空)
	Kind      DialogKind `json:"kind"`      // group / channel / bot
	Members   int        `json:"members"`

	Status    Status    `json:"status"`
	Time      string    `json:"time"`      // 签到时刻 "HH:MM" (24h)
	Frequency Frequency `json:"frequency"` // 频率
	Weekdays  []int     `json:"weekdays"`  // 自定义频率下的星期 (0=周日..6=周六)

	TopicID    int    `json:"topicId"`    // forum 群的话题 ID (0 = 整个群/General)
	TopicTitle string `json:"topicTitle"` // 话题名称 (展示用)

	LangCode      string `json:"langCode"`      // 语言代码, 如 "zh" / "en"
	Message       string `json:"message"`       // 签到内容, 如 "/checkin"
	JitterSeconds int    `json:"jitterSeconds"` // 防风控随机延迟上限 (秒)

	// 回执验证: 开启后, "签到成功" 必须收到机器人/群在发送后回复、且回复 (子串、忽略大小写)
	// 包含 SuccessWords 任一词; 否则只是 "已发送" 而非 "签到成功"。关闭则发送即成功。
	Verify       bool     `json:"verify"`
	SuccessWords []string `json:"successWords"` // 成功词 (Verify 开时必填; 子串匹配)

	Streak          int    `json:"streak"`          // 连续签到天数
	Enabled         bool   `json:"enabled"`         // 是否启用
	NextRunAt       int64  `json:"nextRunAt"`       // 下次计划执行的 Unix 秒 (单一可信源, 前端负责格式化)
	LastRunDate     string `json:"lastRunDate"`     // 最近一次"已发送"的本地日期; "今日是否已执行(防重发)" 的持久事实
	LastSuccessDate string `json:"lastSuccessDate"` // 最近一次"确认成功"的本地日期; 算 streak 用 (验证模式下成功晚于发送, 故与 LastRunDate 分开)
}

// RunEvent 是一次签到运行中的某个状态事件。一次签到产生 1~2 条 (发送 + 异步回执)。
type RunEvent string

const (
	EventSent         RunEvent = "sent"          // 已发送 (验证关 → 即成功 OK=true; 验证开 → OK=false 等回执)
	EventSendFailed   RunEvent = "send_failed"   // 发送失败 (网络/代理/peer)
	EventReplyUnmatch RunEvent = "reply_unmatch" // 收到回复但未命中成功词 (仍可被后续回复升级)
	EventReplyMatch   RunEvent = "reply_match"   // 回执命中成功词 → 签到成功 OK=true
)

// RunLog 是一次签到运行中的一个事件记录。
type RunLog struct {
	TaskID    string   `json:"taskId"`
	AccountID string   `json:"accountId"` // 冗余存账号: 任务删除后日志仍能按账号过滤
	At        int64    `json:"at"`        // Unix 秒
	Kind      RunEvent `json:"kind"`      // 事件类型
	OK        bool     `json:"ok"`        // 是否代表确认成功 (reply_match / 验证关的 sent)
	Message   string   `json:"message"`   // 实际发送的内容
	Reply     string   `json:"reply"`     // 机器人/群的回执原文 (reply_* 事件)
	Err       string   `json:"err"`       // 失败/未确认原因
}

// LogEntry 是带任务标题的事件记录, 供日志页跨任务直接展示
// (避免前端再按 taskID 回查标题)。字段平铺以保证 Wails 绑定干净。
type LogEntry struct {
	TaskID  string   `json:"taskId"`
	Title   string   `json:"title"` // 任务标题 (任务已删除时为空)
	At      int64    `json:"at"`
	Kind    RunEvent `json:"kind"`
	OK      bool     `json:"ok"`
	Message string   `json:"message"`
	Reply   string   `json:"reply"`
	Err     string   `json:"err"`
}

// DayStat 是某一天的签到聚合 (用于概览热力图)。
type DayStat struct {
	Date  string `json:"date"` // YYYY-MM-DD (本地时区)
	Total int    `json:"total"`
	OK    int    `json:"ok"`
}

// Validate 在系统边界校验任务配置的合法性。
// 应用层 (service) 在持久化前调用, 防止非法任务静默存库后永不执行。
func (t CheckinTask) Validate() error {
	if t.PeerID == 0 {
		return errors.New("未选择签到目标 (群组/机器人)")
	}
	if strings.TrimSpace(t.Title) == "" {
		return errors.New("签到目标名称不能为空")
	}
	if _, _, ok := parseHHMM(t.Time); !ok {
		return fmt.Errorf("签到时间格式非法 (应为 HH:MM, 24 小时制): %q", t.Time)
	}
	switch t.Frequency {
	case FreqDaily, FreqWeekdays:
		// 无需额外参数
	case FreqCustom:
		if len(t.Weekdays) == 0 {
			return errors.New("自定义频率需至少选择一个星期")
		}
		for _, d := range t.Weekdays {
			if d < 0 || d > 6 {
				return fmt.Errorf("非法的星期值: %d (应为 0=周日..6=周六)", d)
			}
		}
	default:
		return fmt.Errorf("未知的签到频率: %q", t.Frequency)
	}
	if strings.TrimSpace(t.Message) == "" {
		return errors.New("签到内容不能为空")
	}
	if t.JitterSeconds < 0 {
		return errors.New("随机延迟不能为负")
	}
	if t.Verify && len(nonEmpty(t.SuccessWords)) == 0 {
		return errors.New("开启回执验证时必须至少配置一个成功词")
	}
	return nil
}

// nonEmpty 过滤掉空白词 (成功词去空)。
func nonEmpty(words []string) []string {
	out := make([]string, 0, len(words))
	for _, w := range words {
		if strings.TrimSpace(w) != "" {
			out = append(out, strings.TrimSpace(w))
		}
	}
	return out
}

package core

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"sync"
	"time"
)

// tickInterval 是调度器扫描到期任务的间隔。
const tickInterval = 30 * time.Second

// dateFmt 是 LastRunDate 使用的本地日期格式。
const dateFmt = "2006-01-02"

// Scheduler 周期性扫描所有启用的任务, 在到点时执行签到。
// 它只依赖 core 的端口接口 (Repository / TgClient), 因此可独立测试。
//
// 可靠性模型 (与早期"内存乐观"实现的区别):
//   - "今日是否已签到" 是持久事实 (CheckinTask.LastRunDate), 不再依赖易失的内存 map。
//     重启、手动签到、跨天都自洽, 不会把已签到误重置为待执行。
//   - 调度判定是 "已过 NextRunAt 且今日未执行", 而非 "恰好等于当前分钟"。
//     错过整点 (开机晚、休眠唤醒、卡顿) 也能在下一次 tick 补签, 而非整天漏签。
//   - inflight 去重保证同一任务不会被并发触发两次 (tick 与手动签到竞争)。
type Scheduler struct {
	repo     Repository
	resolver TgResolver // 按任务的 AccountID 路由到对应账号的客户端

	// OnChange 在任务状态发生变化 (签到完成/失败、跨天重置) 后被调用,
	// 供上层 (main) 把变更推送给前端做界面刷新。可为 nil。
	OnChange func()

	// clock 返回当前时间; 可注入以便测试。默认 time.Now。
	clock func() time.Time

	mu       sync.Mutex
	inflight map[string]bool // 正在执行的任务 ID, 防止并发重复触发

	pendMu  sync.Mutex                // 保护 pending
	pending map[pendKey]pendingVerify // (账号, peer) -> 已发送、等回执验证的签到
}

// pendKey 是待确认签到的索引键: 不同账号可对同一个群/机器人各有任务, 须按账号区分。
type pendKey struct {
	accountID string
	peerID    int64
}

// pendingVerify 是一条 "已发送、等回执命中成功词" 的待确认签到。
// 由事件监听 (handleIncoming) 或启动补查 (reconcileAwaiting) 升级为成功。
type pendingVerify struct {
	taskID    string
	accountID string // 任务所属账号 (写日志用)
	peerID    int64
	sentAt    int64
	words     []string
}

// notify 安全触发 OnChange 回调 (nil 时跳过)。
func (s *Scheduler) notify() {
	if s.OnChange != nil {
		s.OnChange()
	}
}

// NewScheduler 构造调度器。
func NewScheduler(repo Repository, resolver TgResolver) *Scheduler {
	return &Scheduler{
		repo:     repo,
		resolver: resolver,
		clock:    time.Now,
		inflight: map[string]bool{},
		pending:  map[pendKey]pendingVerify{},
	}
}

// Start 阻塞运行调度循环, 直到 ctx 被取消。通常以 `go sched.Start(ctx)` 启动。
func (s *Scheduler) Start(ctx context.Context) {
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()
	// 注: 会话新消息的订阅在 main 完成 (telegram.Manager.SetIncomingHandler → HandleIncoming),
	// 每个账号客户端各自订阅并带上账号上下文。
	// 启动先把残留的 "进行中" 复位: 进程上次在签到途中退出会留下持久化的 running,
	// 但 inflight 是内存态、重启已丢失, 不复位会卡死在进行中。
	s.resetStaleRunning()
	// 启动补查: app 关闭期间机器人可能已回复, 对今日仍 awaiting 的验证任务拉一次历史补漏,
	// 并把仍未命中的重新登记进 pending 继续监听。
	s.reconcileAwaiting(ctx)
	// 启动即扫描一次, 不必干等第一个 tick (补签启动前错过的任务)。
	s.tick(ctx, s.clock())
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick(ctx, s.clock())
		}
	}
}

// tick 在某一时刻扫描一次到期任务。抽出为独立方法便于测试。
func (s *Scheduler) tick(ctx context.Context, now time.Time) {
	tasks, err := s.repo.Tasks()
	if err != nil {
		slog.Error("调度: 读取任务失败", "err", err)
		return
	}
	today := now.Format(dateFmt)
	for _, t := range tasks {
		if !t.Enabled || t.Status == StatusPaused {
			continue
		}
		ranToday := t.LastRunDate == today

		// 跨天: 新的一天把昨日的 "已签到/失败/待确认" 复位为待执行。
		// NextRunAt 拉回 "今天的计划时刻" (可能已过) —— 这样若今天该签的因关机/休眠
		// 错过了, 复位后会立即补签, 而不是要等到明天。awaiting 跨天未确认即作罢 (清 pending)。
		if (t.Status == StatusDone || t.Status == StatusFailed || t.Status == StatusAwaiting) && !ranToday {
			if t.Status == StatusAwaiting {
				s.removePending(t.AccountID, t.PeerID)
			}
			t.Status = StatusWaiting
			t.NextRunAt = scheduledFrom(t, now)
			s.save(t)
			s.notify()
		}

		if !s.due(t, now) {
			continue
		}
		// 抢占执行权: 已在执行则跳过, 避免并发重复签到。
		if !s.markInflight(t.ID) {
			continue
		}
		go s.run(ctx, t, true)
	}
}

// due 判断任务在 now 是否应当执行。
//
// 以 NextRunAt (待执行时刻) 为准 + 用 LastRunDate 防止同一周期重复:
//   - NextRunAt 在新建/执行/跨天复位时被正确算定, 编码了 "下一次预期执行时刻";
//     它能区分 "今天漏签了" (NextRunAt 是今天的已过时刻) 与 "今天本不该签"
//     (如时刻之后才新建的任务, NextRunAt 已是明天)。
//   - LastRunDate==today 时直接不再触发, 防止重复签到。
//
// 错过整点的补签由跨天复位把 NextRunAt 拉回今天的计划时刻 (scheduledFrom) 来实现,
// 配合 now>=NextRunAt 即可补上。
func (s *Scheduler) due(t CheckinTask, now time.Time) bool {
	if t.NextRunAt <= 0 {
		return false // 未初始化 (SaveTask 会在保存时算定)
	}
	if t.LastRunDate == now.Format(dateFmt) {
		return false // 今天已执行 (成功或失败), 当天不再触发
	}
	return now.Unix() >= t.NextRunAt && freqAllows(t, now.Weekday())
}

// RunNow 立即执行一次签到 (忽略时间表, 不加随机延迟), 供前端 "立即签到" 调用。
func (s *Scheduler) RunNow(ctx context.Context, id string) (RunLog, error) {
	t, err := s.repo.Task(id)
	if err != nil {
		return RunLog{}, fmt.Errorf("查找任务失败: %w", err)
	}
	if !s.markInflight(id) {
		return RunLog{}, fmt.Errorf("该任务正在执行中, 请稍候")
	}
	return s.run(ctx, t, false), nil
}

// run 执行单个任务的签到, 写入日志并更新任务状态。
// 调用方必须已通过 markInflight 抢占执行权; run 负责在结束时释放。
func (s *Scheduler) run(ctx context.Context, t CheckinTask, jitter bool) (logResult RunLog) {
	defer s.clearInflight(t.ID)
	// panic 边界: 单个任务的 panic 不应拖垮整个进程。
	defer func() {
		if r := recover(); r != nil {
			slog.Error("调度: 签到 panic", "task", t.ID, "title", t.Title, "recover", r)
		}
	}()

	// 立刻标记 "进行中" 并通知前端: jitter + 发送 + 等回执有十几秒,
	// 期间界面显示进行中 (而非看着像未签到), 且按钮可据此禁用防重复点击。
	t.Status = StatusRunning
	s.save(t)
	s.notify()

	if jitter && t.JitterSeconds > 0 {
		delay := time.Duration(rand.Intn(t.JitterSeconds+1)) * time.Second
		select {
		case <-ctx.Done():
			return RunLog{}
		case <-time.After(delay):
		}
	}

	// jitter 睡眠之后再取时间: 23:59 的任务延迟过午夜时, 日期/streak 必须记到实际发送日。
	now := s.clock()
	sentAt := now.Unix()
	var sendErr error
	if client, ok := s.resolver.Resolve(t.AccountID); ok {
		sendErr = client.SendMessage(ctx, t.PeerID, t.TopicID, t.Message)
	} else {
		sendErr = fmt.Errorf("账号客户端不可用 (account=%s)", t.AccountID)
	}
	log := RunLog{TaskID: t.ID, AccountID: t.AccountID, At: sentAt, Message: t.Message}
	today := now.Format(dateFmt)

	switch {
	case sendErr != nil:
		// 投递本身失败 (网络/代理/peer 解析)。
		log.Kind = EventSendFailed
		log.OK = false
		log.Err = sendErr.Error()
		t.Status = StatusFailed
		slog.Warn("调度: 签到发送失败", "task", t.ID, "title", t.Title, "err", sendErr)
	case t.Verify:
		// 已发送, 开了回执验证: 先记 "已发送·待确认", 由事件监听异步等机器人回复升级。
		log.Kind = EventSent
		log.OK = false
		t.Status = StatusAwaiting
		s.addPending(pendingVerify{taskID: t.ID, accountID: t.AccountID, peerID: t.PeerID, sentAt: sentAt, words: nonEmpty(t.SuccessWords)})
		slog.Info("调度: 已发送, 等待回执验证", "task", t.ID, "title", t.Title)
	default:
		// 已发送, 未开验证: 发送即成功。
		log.Kind = EventSent
		log.OK = true
		t.Streak = nextStreak(t.Streak, t.LastSuccessDate, now)
		t.LastSuccessDate = today
		t.Status = StatusDone
		slog.Info("调度: 签到成功 (发送即成功)", "task", t.ID, "title", t.Title, "streak", t.Streak)
	}

	if err := s.repo.AppendLog(log); err != nil {
		slog.Error("调度: 写日志失败", "task", t.ID, "err", err)
	}
	// "今日已执行" (防当天反复触发): 无论发送成功/失败都置今日; 验证开时成功与否由回执异步决定。
	t.LastRunDate = today
	t.NextRunAt = NextRunAt(t, now)
	if err := s.repo.SaveTask(t); err != nil {
		// 状态已变但落库失败: 记录详尽上下文, 便于排障 (内存与 DB 可能短暂不一致)。
		slog.Error("调度: 保存任务状态失败, 状态可能不一致", "task", t.ID, "status", t.Status, "err", err)
	}
	s.notify()
	return log
}

// addPending 登记一条待回执验证的签到 (同一 peer 以最新发送为准)。
func (s *Scheduler) addPending(p pendingVerify) {
	s.pendMu.Lock()
	s.pending[pendKey{p.accountID, p.peerID}] = p
	s.pendMu.Unlock()
}

// removePending 移除某账号某 peer 的待确认登记 (确认成功 / 跨天作罢时)。
func (s *Scheduler) removePending(accountID string, peerID int64) {
	s.pendMu.Lock()
	delete(s.pending, pendKey{accountID, peerID})
	s.pendMu.Unlock()
}

// HandleIncoming 处理某账号收到的会话新消息: 命中待确认签到的成功词则升级为成功,
// 否则记一条未匹配。由 telegram.Manager 按账号上下文在后台 goroutine 调用。
func (s *Scheduler) HandleIncoming(accountID string, ev IncomingMessage) {
	s.pendMu.Lock()
	p, ok := s.pending[pendKey{accountID, ev.PeerID}]
	s.pendMu.Unlock()
	if !ok || ev.Date < p.sentAt {
		return // 该会话无待确认签到, 或消息早于本次发送
	}
	now := s.clock()
	if MatchSuccess(ev.Text, p.words) {
		s.confirmSuccess(p, ev.Text, now)
		return
	}
	// 收到回复但未命中成功词: 记一条 reply_unmatch, 保留 pending (后续消息仍可升级)。
	if err := s.repo.AppendLog(RunLog{
		TaskID: p.taskID, AccountID: p.accountID, At: now.Unix(), Kind: EventReplyUnmatch, OK: false,
		Reply: ev.Text, Err: "回执未含成功词",
	}); err != nil {
		slog.Error("回执验证: 写未匹配日志失败", "task", p.taskID, "err", err)
	}
	s.notify()
}

// confirmSuccess 把一条待确认签到升级为 "签到成功" (写 reply_match、加 streak、转 done)。
func (s *Scheduler) confirmSuccess(p pendingVerify, reply string, now time.Time) {
	s.removePending(p.accountID, p.peerID)
	t, err := s.repo.Task(p.taskID)
	if err != nil {
		slog.Warn("回执验证: 查任务失败 (跳过升级)", "task", p.taskID, "err", err)
		return
	}
	// 仅在仍 awaiting 时升级, 避免把已被跨天复位/暂停/删除的任务误标成功。
	if t.Status != StatusAwaiting {
		return
	}
	if err := s.repo.AppendLog(RunLog{
		TaskID: t.ID, AccountID: t.AccountID, At: now.Unix(), Kind: EventReplyMatch, OK: true, Reply: reply,
	}); err != nil {
		slog.Error("回执验证: 写成功日志失败", "task", t.ID, "err", err)
	}
	t.Streak = nextStreak(t.Streak, t.LastSuccessDate, now)
	t.LastSuccessDate = now.Format(dateFmt)
	t.Status = StatusDone
	if err := s.repo.SaveTask(t); err != nil {
		slog.Error("回执验证: 保存任务失败", "task", t.ID, "err", err)
	}
	slog.Info("回执验证: 签到成功", "task", t.ID, "title", t.Title, "streak", t.Streak)
	s.notify()
}

// reconcileAwaiting 启动补查: app 关闭期间机器人可能已回复。对今日仍 awaiting 的验证任务,
// 取今天 "已发送" 事件的时刻, 拉一次会话历史补漏; 命中则升级, 否则重新登记 pending 继续监听。
func (s *Scheduler) reconcileAwaiting(ctx context.Context) {
	tasks, err := s.repo.Tasks()
	if err != nil {
		slog.Error("回执补查: 读取任务失败", "err", err)
		return
	}
	today := s.clock().Format(dateFmt)
	for _, t := range tasks {
		if t.Status != StatusAwaiting || !t.Verify || t.LastRunDate != today {
			continue
		}
		sentAt := s.todaySentAt(t.ID, today)
		if sentAt == 0 {
			continue
		}
		words := nonEmpty(t.SuccessWords)
		p := pendingVerify{taskID: t.ID, accountID: t.AccountID, peerID: t.PeerID, sentAt: sentAt, words: words}
		client, okc := s.resolver.Resolve(t.AccountID)
		if !okc {
			slog.Warn("回执补查: 账号客户端不可用 (仅登记监听)", "task", t.ID, "account", t.AccountID)
			s.addPending(p)
			continue
		}
		msgs, err := client.RecentIncoming(ctx, t.PeerID, sentAt)
		if err != nil {
			slog.Warn("回执补查: 拉历史失败 (仅登记监听)", "task", t.ID, "err", err)
			s.addPending(p)
			continue
		}
		matched := false
		for _, m := range msgs {
			if MatchSuccess(m.Text, words) {
				s.confirmSuccess(p, m.Text, s.clock())
				matched = true
				break
			}
		}
		if !matched {
			s.addPending(p) // 仍未命中: 继续实时监听后续回复
		}
	}
}

// todaySentAt 返回某任务今天 "已发送" 事件的时刻 (Unix 秒), 无则 0。
func (s *Scheduler) todaySentAt(taskID, today string) int64 {
	logs, err := s.repo.Logs(taskID)
	if err != nil {
		return 0
	}
	for _, l := range logs { // Logs 按 at 倒序, 取今天最近的 sent
		if l.Kind != EventSent {
			continue
		}
		if time.Unix(l.At, 0).In(s.clock().Location()).Format(dateFmt) == today {
			return l.At
		}
	}
	return 0
}

// resetStaleRunning 把残留的 "进行中" 状态复位为待执行 (启动时调用)。
// running 是瞬时执行态, 仅在 run() 期间有效; 进程重启后内存 inflight 已清空,
// 持久化里若仍有 running 必是上次异常退出的残留, 复位避免界面卡在进行中。
func (s *Scheduler) resetStaleRunning() {
	tasks, err := s.repo.Tasks()
	if err != nil {
		slog.Error("调度: 复位残留进行中状态时读取任务失败", "err", err)
		return
	}
	changed := false
	for _, t := range tasks {
		if t.Status == StatusRunning {
			t.Status = StatusWaiting
			s.save(t)
			changed = true
		}
	}
	if changed {
		s.notify()
	}
}

// save 持久化任务并记录失败 (跨天重置等非签到路径用)。
func (s *Scheduler) save(t CheckinTask) {
	if err := s.repo.SaveTask(t); err != nil {
		slog.Error("调度: 保存任务失败", "task", t.ID, "err", err)
	}
}

// markInflight 尝试抢占某任务的执行权; 返回 false 表示已在执行中。
func (s *Scheduler) markInflight(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inflight[id] {
		return false
	}
	s.inflight[id] = true
	return true
}

// clearInflight 释放某任务的执行权。
func (s *Scheduler) clearInflight(id string) {
	s.mu.Lock()
	delete(s.inflight, id)
	s.mu.Unlock()
}

// nextStreak 由上次成功日期推算新的连续签到天数。
//   - 上次就是今天: 同日重复签到, 连续天数不变。
//   - 上次是昨天: 连续 +1。
//   - 上次更早 (或从未): 断签, 从 1 重新开始。
func nextStreak(prev int, lastRunDate string, now time.Time) int {
	today := now.Format(dateFmt)
	if lastRunDate == today {
		if prev < 1 {
			return 1
		}
		return prev
	}
	yesterday := now.AddDate(0, 0, -1).Format(dateFmt)
	if lastRunDate == yesterday {
		return prev + 1
	}
	return 1
}

// freqAllows 判断频率是否允许在某个星期几执行。
func freqAllows(t CheckinTask, wd time.Weekday) bool {
	switch t.Frequency {
	case FreqDaily:
		return true
	case FreqWeekdays:
		return wd >= time.Monday && wd <= time.Friday
	case FreqCustom:
		for _, d := range t.Weekdays {
			if time.Weekday(d) == wd {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// NextRunAt 计算严格晚于 now 的下一次允许执行时刻 (Unix 秒)。无合法时刻时返回 0。
// 用于新建/编辑任务、以及一次执行完成后前进到下一轮 (不会立即重复触发当天)。
func NextRunAt(t CheckinTask, now time.Time) int64 {
	h, m, ok := parseHHMM(t.Time)
	if !ok {
		return 0
	}
	for i := range 8 {
		day := now.AddDate(0, 0, i)
		cand := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, now.Location())
		if cand.After(now) && freqAllows(t, cand.Weekday()) {
			return cand.Unix()
		}
	}
	return 0
}

// scheduledFrom 返回从今天起 (含今天已过去的时刻) 第一个符合频率的计划时刻。
// 与 NextRunAt 的区别: 允许返回今天已过去的时刻 —— 用于跨天复位, 使错过的当天签到能被补上。
func scheduledFrom(t CheckinTask, ref time.Time) int64 {
	h, m, ok := parseHHMM(t.Time)
	if !ok {
		return 0
	}
	for i := range 8 {
		day := ref.AddDate(0, 0, i)
		if freqAllows(t, day.Weekday()) {
			cand := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, ref.Location())
			return cand.Unix()
		}
	}
	return 0
}

// parseHHMM 解析 "HH:MM" 为小时与分钟。
func parseHHMM(s string) (h, m int, ok bool) {
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil {
		return 0, 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

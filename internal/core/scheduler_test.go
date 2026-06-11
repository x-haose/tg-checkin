package core

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

var errNotFound = errors.New("task not found")

// ---- 测试替身 ----

type fakeRepo struct {
	mu      sync.Mutex
	tasks   map[string]CheckinTask
	logs    []RunLog
	saveErr error
}

func newFakeRepo(ts ...CheckinTask) *fakeRepo {
	r := &fakeRepo{tasks: map[string]CheckinTask{}}
	for _, t := range ts {
		r.tasks[t.ID] = t
	}
	return r
}

func (r *fakeRepo) Tasks() ([]CheckinTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]CheckinTask, 0, len(r.tasks))
	for _, t := range r.tasks {
		out = append(out, t)
	}
	return out, nil
}

func (r *fakeRepo) Task(id string) (CheckinTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tasks[id]
	if !ok {
		return CheckinTask{}, errNotFound
	}
	return t, nil
}

func (r *fakeRepo) SaveTask(t CheckinTask) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.saveErr != nil {
		return r.saveErr
	}
	r.tasks[t.ID] = t
	return nil
}

func (r *fakeRepo) get(id string) CheckinTask {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tasks[id]
}

func (r *fakeRepo) DeleteTask(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tasks, id)
	return nil
}

func (r *fakeRepo) AppendLog(l RunLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs = append(r.logs, l)
	return nil
}

func (r *fakeRepo) Logs(string) ([]RunLog, error)               { return nil, nil }
func (r *fakeRepo) RecentLogs(string, int) ([]LogEntry, error)  { return nil, nil }
func (r *fakeRepo) DailyStats(string, int64) ([]DayStat, error) { return nil, nil }
func (r *fakeRepo) StoredAccounts() ([]StoredAccount, error)    { return nil, nil }
func (r *fakeRepo) SaveStoredAccount(StoredAccount) error       { return nil }
func (r *fakeRepo) DeleteStoredAccount(string) error            { return nil }
func (r *fakeRepo) DeleteTasksByAccount(string) error           { return nil }

func (r *fakeRepo) TasksByAccount(accountID string) ([]CheckinTask, error) {
	all, _ := r.Tasks()
	out := make([]CheckinTask, 0, len(all))
	for _, t := range all {
		if t.AccountID == accountID {
			out = append(out, t)
		}
	}
	return out, nil
}

type fakeTg struct {
	mu      sync.Mutex
	sent    int
	sendErr error
	onMsg   func(IncomingMessage) // 订阅的消息回调 (测试可借此模拟机器人回执)
	onSend  func()                // 发送时回调 (测试用, 可观察发送时刻的任务状态)
}

func (t *fakeTg) SendMessage(context.Context, int64, int, string) error {
	t.mu.Lock()
	hook := t.onSend
	t.sent++
	err := t.sendErr
	t.mu.Unlock()
	if hook != nil {
		hook()
	}
	return err
}

func (t *fakeTg) SubscribeMessages(fn func(IncomingMessage)) {
	t.mu.Lock()
	t.onMsg = fn
	t.mu.Unlock()
}

func (t *fakeTg) RecentIncoming(context.Context, int64, int64) ([]IncomingMessage, error) {
	return nil, nil
}

// deliver 模拟收到一条会话消息 (测试用)。
func (t *fakeTg) deliver(ev IncomingMessage) {
	t.mu.Lock()
	fn := t.onMsg
	t.mu.Unlock()
	if fn != nil {
		fn(ev)
	}
}
func (t *fakeTg) sentCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sent
}

func (t *fakeTg) Account(context.Context) (Account, error)                { return Account{}, nil }
func (t *fakeTg) StartLogin(context.Context, string) error                { return nil }
func (t *fakeTg) SubmitCode(context.Context, string) (Account, error)     { return Account{}, nil }
func (t *fakeTg) SubmitPassword(context.Context, string) (Account, error) { return Account{}, nil }
func (t *fakeTg) Logout(context.Context) error                            { return nil }
func (t *fakeTg) Dialogs(context.Context) ([]Dialog, error)               { return nil, nil }
func (t *fakeTg) RefreshDialogs(context.Context) ([]Dialog, error)        { return nil, nil }
func (t *fakeTg) Folders(context.Context) ([]Folder, error)               { return nil, nil }
func (t *fakeTg) Topics(context.Context, int64) ([]Topic, error)          { return nil, nil }
func (t *fakeTg) ResolvePeer(context.Context, string) (Dialog, error)     { return Dialog{}, nil }
func (t *fakeTg) SetProxy(context.Context, string) error                  { return nil }
func (t *fakeTg) SetCredentials(context.Context, int, string) error       { return nil }

// 已知星期的固定日期 (避免硬编码星期猜错):
//
//	2024-01-01 周一, 01-03 周三, 01-05 周五, 01-06 周六
func at(y, mo, d, h, mi int) time.Time {
	return time.Date(y, time.Month(mo), d, h, mi, 0, 0, time.Local)
}

func newSched(now time.Time, repo *fakeRepo, tg *fakeTg) *Scheduler {
	s := NewScheduler(repo, SingleResolver{Client: tg})
	s.clock = func() time.Time { return now }
	return s
}

// ---- 纯函数 ----

func TestNextStreak(t *testing.T) {
	now := at(2024, 1, 3, 10, 0) // 周三
	cases := []struct {
		name string
		prev int
		last string
		want int
	}{
		{"首次签到", 0, "", 1},
		{"昨天连续 → +1", 5, "2024-01-02", 6},
		{"同日重复 → 不变", 5, "2024-01-03", 5},
		{"断签数日 → 重置为 1", 5, "2023-12-20", 1},
		{"同日但 prev 为 0 → 1", 0, "2024-01-03", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := nextStreak(c.prev, c.last, now); got != c.want {
				t.Fatalf("nextStreak(%d,%q) = %d, 期望 %d", c.prev, c.last, got, c.want)
			}
		})
	}
}

func TestNextRunAt(t *testing.T) {
	cases := []struct {
		name string
		task CheckinTask
		now  time.Time
		want time.Time
	}{
		{"daily 今日已过 → 明天", CheckinTask{Time: "09:00", Frequency: FreqDaily}, at(2024, 1, 3, 15, 0), at(2024, 1, 4, 9, 0)},
		{"daily 今日未到 → 今天", CheckinTask{Time: "16:00", Frequency: FreqDaily}, at(2024, 1, 3, 15, 0), at(2024, 1, 3, 16, 0)},
		{"weekdays 周五晚 → 下周一", CheckinTask{Time: "09:00", Frequency: FreqWeekdays}, at(2024, 1, 5, 20, 0), at(2024, 1, 8, 9, 0)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NextRunAt(c.task, c.now); got != c.want.Unix() {
				t.Fatalf("NextRunAt = %d, 期望 %d", got, c.want.Unix())
			}
		})
	}
}

func TestScheduledFrom(t *testing.T) {
	// 关机后开机: 今天 09:00 已过, 仍应返回今天 09:00 (供补签)。
	got := scheduledFrom(CheckinTask{Time: "09:00", Frequency: FreqDaily}, at(2024, 1, 3, 11, 0))
	if got != at(2024, 1, 3, 9, 0).Unix() {
		t.Fatalf("daily 补签 = %d, 期望今天 09:00 = %d", got, at(2024, 1, 3, 9, 0).Unix())
	}
	// 工作日任务在周六: 跳到下周一。
	got = scheduledFrom(CheckinTask{Time: "09:00", Frequency: FreqWeekdays}, at(2024, 1, 6, 11, 0))
	if got != at(2024, 1, 8, 9, 0).Unix() {
		t.Fatalf("weekdays 周六 = %d, 期望下周一 09:00 = %d", got, at(2024, 1, 8, 9, 0).Unix())
	}
}

// ---- run: 执行后状态 ----

func TestRunSuccess(t *testing.T) {
	now := at(2024, 1, 3, 9, 0)
	task := CheckinTask{ID: "t1", PeerID: 1, Time: "09:00", Frequency: FreqDaily, Message: "/checkin", Status: StatusWaiting, Streak: 3, LastRunDate: "2024-01-02", LastSuccessDate: "2024-01-02", Enabled: true}
	repo := newFakeRepo(task)
	tg := &fakeTg{}
	s := newSched(now, repo, tg)

	s.run(context.Background(), task, false)

	got := repo.get("t1")
	if got.Status != StatusDone {
		t.Errorf("status = %q, 期望 done", got.Status)
	}
	if got.LastRunDate != "2024-01-03" {
		t.Errorf("lastRunDate = %q, 期望 2024-01-03", got.LastRunDate)
	}
	if got.LastSuccessDate != "2024-01-03" {
		t.Errorf("lastSuccessDate = %q, 期望 2024-01-03", got.LastSuccessDate)
	}
	if got.Streak != 4 {
		t.Errorf("streak = %d, 期望 4 (昨天连续 +1)", got.Streak)
	}
	if got.NextRunAt != at(2024, 1, 4, 9, 0).Unix() {
		t.Errorf("nextRunAt 应前进到明天 09:00")
	}
	if tg.sentCount() != 1 {
		t.Errorf("应发送 1 次, 实际 %d", tg.sentCount())
	}
}

func TestRunFailure(t *testing.T) {
	now := at(2024, 1, 3, 9, 0)
	task := CheckinTask{ID: "t1", PeerID: 1, Time: "09:00", Frequency: FreqDaily, Message: "/checkin", Status: StatusWaiting, Streak: 3, LastRunDate: "2024-01-02", Enabled: true}
	repo := newFakeRepo(task)
	tg := &fakeTg{sendErr: context.DeadlineExceeded}
	s := newSched(now, repo, tg)

	s.run(context.Background(), task, false)

	got := repo.get("t1")
	if got.Status != StatusFailed {
		t.Errorf("status = %q, 期望 failed", got.Status)
	}
	if got.LastRunDate != "2024-01-03" {
		t.Errorf("失败也应记录当日, 避免当天反复重试; lastRunDate = %q", got.LastRunDate)
	}
	if got.Streak != 3 {
		t.Errorf("失败不应改变连续天数; streak = %d, 期望 3", got.Streak)
	}
	if len(repo.logs) != 1 || repo.logs[0].OK {
		t.Errorf("应写入一条失败日志")
	}
}

// ---- 回执验证 ----

// 验证开启: 发送后应进入 awaiting; 收到命中成功词的回复后升级为 done 并加 streak。
func TestRunVerifyMatch(t *testing.T) {
	now := at(2024, 1, 3, 9, 0)
	task := CheckinTask{
		ID: "t1", PeerID: 7, Time: "09:00", Frequency: FreqDaily, Message: "/checkin",
		Status: StatusWaiting, Streak: 3, LastSuccessDate: "2024-01-02", Enabled: true,
		Verify: true, SuccessWords: []string{"签到成功"},
	}
	repo := newFakeRepo(task)
	tg := &fakeTg{}
	s := newSched(now, repo, tg)
	tg.SubscribeMessages(func(ev IncomingMessage) { s.HandleIncoming("", ev) })

	s.run(context.Background(), task, false)

	if got := repo.get("t1").Status; got != StatusAwaiting {
		t.Fatalf("发送后应为 awaiting, 实际 %q", got)
	}
	// 模拟机器人回复命中成功词。
	tg.deliver(IncomingMessage{PeerID: 7, Text: "@你 签到成功, 积分+10", Date: now.Unix() + 2})

	got := repo.get("t1")
	if got.Status != StatusDone {
		t.Errorf("命中成功词后应为 done, 实际 %q", got.Status)
	}
	if got.Streak != 4 {
		t.Errorf("确认成功应 streak+1 = 4, 实际 %d", got.Streak)
	}
	kinds := logKinds(repo.logs)
	if kinds != "sent,reply_match" {
		t.Errorf("应有 sent + reply_match 两条事件, 实际 %q", kinds)
	}
}

// 验证开启: 收到不含成功词的回复 → 记 reply_unmatch, 仍停在 awaiting (可被后续回复升级)。
func TestRunVerifyUnmatch(t *testing.T) {
	now := at(2024, 1, 3, 9, 0)
	task := CheckinTask{
		ID: "t1", PeerID: 7, Time: "09:00", Frequency: FreqDaily, Message: "/checkin",
		Status: StatusWaiting, Enabled: true, Verify: true, SuccessWords: []string{"签到成功"},
	}
	repo := newFakeRepo(task)
	tg := &fakeTg{}
	s := newSched(now, repo, tg)
	tg.SubscribeMessages(func(ev IncomingMessage) { s.HandleIncoming("", ev) })

	s.run(context.Background(), task, false)
	tg.deliver(IncomingMessage{PeerID: 7, Text: "处理中, 请稍候", Date: now.Unix() + 2})

	if got := repo.get("t1").Status; got != StatusAwaiting {
		t.Errorf("未命中应仍为 awaiting, 实际 %q", got)
	}
	if kinds := logKinds(repo.logs); kinds != "sent,reply_unmatch" {
		t.Errorf("应有 sent + reply_unmatch, 实际 %q", kinds)
	}

	// 随后真正的成功回复到来 → 升级为 done。
	tg.deliver(IncomingMessage{PeerID: 7, Text: "签到成功!", Date: now.Unix() + 5})
	if got := repo.get("t1").Status; got != StatusDone {
		t.Errorf("后续命中应升级为 done, 实际 %q", got)
	}
}

func logKinds(logs []RunLog) string {
	parts := make([]string, len(logs))
	for i, l := range logs {
		parts[i] = string(l.Kind)
	}
	return strings.Join(parts, ",")
}

// ---- 进行中状态 ----

// run 应在实际发送前把任务标记为 "进行中", 供前端展示并禁用重复点击。
func TestRunMarksRunningBeforeSend(t *testing.T) {
	now := at(2024, 1, 3, 9, 0)
	task := CheckinTask{ID: "t1", PeerID: 1, Time: "09:00", Frequency: FreqDaily, Message: "/checkin", Status: StatusWaiting, Enabled: true}
	repo := newFakeRepo(task)
	tg := &fakeTg{}
	s := newSched(now, repo, tg)

	var statusAtSend Status
	tg.onSend = func() { statusAtSend = repo.get("t1").Status }

	s.run(context.Background(), task, false)

	if statusAtSend != StatusRunning {
		t.Errorf("发送时任务状态应为 running, 实际 %q", statusAtSend)
	}
	if got := repo.get("t1").Status; got != StatusDone {
		t.Errorf("完成后状态应为 done, 实际 %q", got)
	}
}

// 启动时残留的 "进行中" (上次异常退出) 应被复位为待执行。
func TestResetStaleRunning(t *testing.T) {
	repo := newFakeRepo(
		CheckinTask{ID: "a", Status: StatusRunning, Enabled: true},
		CheckinTask{ID: "b", Status: StatusDone, Enabled: true},
	)
	s := newSched(at(2024, 1, 3, 9, 0), repo, &fakeTg{})

	s.resetStaleRunning()

	if got := repo.get("a").Status; got != StatusWaiting {
		t.Errorf("残留 running 应复位为 waiting, 实际 %q", got)
	}
	if got := repo.get("b").Status; got != StatusDone {
		t.Errorf("其它状态不应被改动, 实际 %q", got)
	}
}

// ---- 问题 1 回归: 手动 "立即签到" 后, 不被随后的 tick 重置为待执行 ----

func TestManualRunNotResetByTick(t *testing.T) {
	now := at(2024, 1, 3, 15, 0)
	task := CheckinTask{ID: "t1", PeerID: 1, Time: "09:00", Frequency: FreqDaily, Message: "/checkin", Status: StatusWaiting, Enabled: true}
	repo := newFakeRepo(task)
	tg := &fakeTg{}
	s := newSched(now, repo, tg)

	// 用户手动立即签到 (同步完成)。
	if _, err := s.RunNow(context.Background(), "t1"); err != nil {
		t.Fatalf("RunNow 出错: %v", err)
	}
	if repo.get("t1").Status != StatusDone {
		t.Fatalf("手动签到后应为 done")
	}

	// 30 秒后的下一次 tick 不应把它打回 waiting, 也不应重复签到。
	s.tick(context.Background(), at(2024, 1, 3, 15, 0))
	time.Sleep(20 * time.Millisecond) // 给可能误触发的 goroutine 一点时间

	got := repo.get("t1")
	if got.Status != StatusDone {
		t.Errorf("tick 后状态被错误重置为 %q, 期望保持 done", got.Status)
	}
	if tg.sentCount() != 1 {
		t.Errorf("不应重复签到; 发送次数 = %d, 期望 1", tg.sentCount())
	}
}

// ---- 跨天复位 ----

func TestTickCrossDayReset(t *testing.T) {
	task := CheckinTask{ID: "t1", PeerID: 1, Time: "09:00", Frequency: FreqDaily, Message: "/checkin", Status: StatusDone, LastRunDate: "2024-01-02", Enabled: true, NextRunAt: at(2024, 1, 2, 9, 0).Unix()}
	repo := newFakeRepo(task)
	tg := &fakeTg{}
	now := at(2024, 1, 3, 8, 0) // 新的一天, 09:00 未到
	s := newSched(now, repo, tg)

	s.tick(context.Background(), now)
	time.Sleep(20 * time.Millisecond)

	got := repo.get("t1")
	if got.Status != StatusWaiting {
		t.Errorf("跨天后应复位为 waiting, 实际 %q", got.Status)
	}
	if got.NextRunAt != at(2024, 1, 3, 9, 0).Unix() {
		t.Errorf("NextRunAt 应复位到今天 09:00")
	}
	if tg.sentCount() != 0 {
		t.Errorf("09:00 未到, 不应签到; 实际发送 %d", tg.sentCount())
	}
}

// ---- 补签: 错过当天时刻后开机, 应当天补签 ----

func TestTickCatchUpAfterDowntime(t *testing.T) {
	task := CheckinTask{ID: "t1", PeerID: 1, Time: "09:00", Frequency: FreqDaily, Message: "/checkin", Status: StatusDone, LastRunDate: "2024-01-02", Enabled: true, NextRunAt: at(2024, 1, 2, 9, 0).Unix()}
	repo := newFakeRepo(task)
	tg := &fakeTg{}
	now := at(2024, 1, 3, 11, 0) // 开机已是 11:00, 今天 09:00 已过且未签
	s := newSched(now, repo, tg)

	s.tick(context.Background(), now)

	// tick 内部复位后会异步 go run; 轮询等待其完成。
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if repo.get("t1").Status == StatusDone && repo.get("t1").LastRunDate == "2024-01-03" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	got := repo.get("t1")
	if got.LastRunDate != "2024-01-03" || got.Status != StatusDone {
		t.Errorf("应补签今天; 状态 %q lastRunDate %q", got.Status, got.LastRunDate)
	}
	if tg.sentCount() != 1 {
		t.Errorf("补签应发送 1 次; 实际 %d", tg.sentCount())
	}
}

// ---- 今日未到点: NextRunAt 在未来时不应执行 ----
// 同时覆盖 "时刻之后才新建的任务今天不该补签" (其 NextRunAt 已指向明天)。

func TestTickNotDueBeforeScheduled(t *testing.T) {
	cases := []struct {
		name      string
		nextRunAt int64
	}{
		{"今日时刻未到", at(2024, 1, 3, 13, 20).Unix()},
		{"时刻之后新建_NextRunAt已是明天_今天不补签", at(2024, 1, 4, 9, 0).Unix()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			task := CheckinTask{
				ID: "t1", PeerID: 1, Time: "09:00", Frequency: FreqDaily, Message: "/checkin",
				Status: StatusWaiting, LastRunDate: "", NextRunAt: c.nextRunAt, Enabled: true,
			}
			repo := newFakeRepo(task)
			tg := &fakeTg{}
			now := at(2024, 1, 3, 10, 0) // 今天 10:00
			s := newSched(now, repo, tg)

			s.tick(context.Background(), now)
			time.Sleep(20 * time.Millisecond)

			if tg.sentCount() != 0 {
				t.Errorf("不应签到; 实际发送 %d", tg.sentCount())
			}
		})
	}
}

// ---- inflight 去重: 执行中再次触发被拒 ----

func TestRunNowRejectedWhileInflight(t *testing.T) {
	task := CheckinTask{ID: "t1", PeerID: 1, Time: "09:00", Frequency: FreqDaily, Message: "/checkin", Enabled: true}
	repo := newFakeRepo(task)
	tg := &fakeTg{}
	s := newSched(at(2024, 1, 3, 9, 0), repo, tg)

	s.markInflight("t1") // 模拟已在执行
	if _, err := s.RunNow(context.Background(), "t1"); err == nil {
		t.Errorf("执行中再次 RunNow 应返回错误")
	}
	if tg.sentCount() != 0 {
		t.Errorf("不应发送; 实际 %d", tg.sentCount())
	}
}

// ---- 暂停/停用任务被跳过 ----

func TestTickSkipsPausedAndDisabled(t *testing.T) {
	now := at(2024, 1, 3, 9, 0)
	paused := CheckinTask{ID: "p", PeerID: 1, Time: "09:00", Frequency: FreqDaily, Message: "x", Status: StatusPaused, Enabled: true, NextRunAt: at(2024, 1, 3, 9, 0).Unix()}
	disabled := CheckinTask{ID: "d", PeerID: 2, Time: "09:00", Frequency: FreqDaily, Message: "x", Status: StatusWaiting, Enabled: false, NextRunAt: at(2024, 1, 3, 9, 0).Unix()}
	repo := newFakeRepo(paused, disabled)
	tg := &fakeTg{}
	s := newSched(now, repo, tg)

	s.tick(context.Background(), now)
	time.Sleep(20 * time.Millisecond)

	if tg.sentCount() != 0 {
		t.Errorf("暂停/停用任务不应执行; 实际发送 %d", tg.sentCount())
	}
}

// ---- 多账号路由 ----

// mapResolver 按账号映射到不同 fake 客户端 (多账号路由测试)。
type mapResolver map[string]*fakeTg

func (m mapResolver) Resolve(accountID string) (TgClient, bool) {
	c, ok := m[accountID]
	return c, ok
}

// 两个账号的任务应各自路由到所属账号的客户端; 账号不可用的任务记发送失败。
func TestRunRoutesByAccount(t *testing.T) {
	now := at(2024, 1, 3, 9, 0)
	taskA := CheckinTask{ID: "ta", AccountID: "acct-a", PeerID: 1, Time: "09:00", Frequency: FreqDaily, Message: "/a", Status: StatusWaiting, Enabled: true}
	taskB := CheckinTask{ID: "tb", AccountID: "acct-b", PeerID: 2, Time: "09:00", Frequency: FreqDaily, Message: "/b", Status: StatusWaiting, Enabled: true}
	taskX := CheckinTask{ID: "tx", AccountID: "acct-gone", PeerID: 3, Time: "09:00", Frequency: FreqDaily, Message: "/x", Status: StatusWaiting, Enabled: true}
	repo := newFakeRepo(taskA, taskB, taskX)
	tgA, tgB := &fakeTg{}, &fakeTg{}
	s := NewScheduler(repo, mapResolver{"acct-a": tgA, "acct-b": tgB})
	s.clock = func() time.Time { return now }

	s.run(context.Background(), taskA, false)
	s.run(context.Background(), taskB, false)
	s.run(context.Background(), taskX, false)

	if tgA.sentCount() != 1 || tgB.sentCount() != 1 {
		t.Fatalf("各账号客户端应各发送 1 次, 实际 a=%d b=%d", tgA.sentCount(), tgB.sentCount())
	}
	if got := repo.get("ta").Status; got != StatusDone {
		t.Errorf("ta 应签到成功, 实际 %q", got)
	}
	if got := repo.get("tx").Status; got != StatusFailed {
		t.Errorf("账号不可用的任务应失败, 实际 %q", got)
	}
}

// 不同账号对同一 peer 的待确认签到互不串扰 (pending 键含账号)。
func TestHandleIncomingScopedByAccount(t *testing.T) {
	now := at(2024, 1, 3, 9, 0)
	taskA := CheckinTask{ID: "ta", AccountID: "acct-a", PeerID: 7, Time: "09:00", Frequency: FreqDaily, Message: "/c", Status: StatusWaiting, Enabled: true, Verify: true, SuccessWords: []string{"成功"}}
	taskB := CheckinTask{ID: "tb", AccountID: "acct-b", PeerID: 7, Time: "09:00", Frequency: FreqDaily, Message: "/c", Status: StatusWaiting, Enabled: true, Verify: true, SuccessWords: []string{"成功"}}
	repo := newFakeRepo(taskA, taskB)
	tgA, tgB := &fakeTg{}, &fakeTg{}
	s := NewScheduler(repo, mapResolver{"acct-a": tgA, "acct-b": tgB})
	s.clock = func() time.Time { return now }

	s.run(context.Background(), taskA, false)
	s.run(context.Background(), taskB, false)

	// 只有账号 A 收到成功回执: A 升级 done, B 仍 awaiting。
	s.HandleIncoming("acct-a", IncomingMessage{PeerID: 7, Text: "签到成功", Date: now.Unix() + 2})
	if got := repo.get("ta").Status; got != StatusDone {
		t.Errorf("ta 应升级 done, 实际 %q", got)
	}
	if got := repo.get("tb").Status; got != StatusAwaiting {
		t.Errorf("tb 不应被 A 的回执升级, 实际 %q", got)
	}
}

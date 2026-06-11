package service

import (
	"testing"

	"github.com/x-haose/tg-checkin/internal/core"
	"github.com/x-haose/tg-checkin/internal/infra/storage"
	"github.com/x-haose/tg-checkin/internal/infra/telegram"
)

// 用内存仓库 + TG 桩 + 调度器组装 CheckinService, 验证应用层数据通路。
func newCheckinSvc() *CheckinService {
	repo := storage.NewMemory()
	// 示例数据归属测试账号: 工作区视角下 ListTasks 只看当前账号。
	tasks, _ := repo.Tasks()
	for _, t := range tasks {
		t.AccountID = "test-acct"
		_ = repo.SaveTask(t)
	}
	sched := core.NewScheduler(repo, core.SingleResolver{Client: telegram.NewStub()})
	return NewCheckinService(repo, sched, func() string { return "test-acct" })
}

func TestCheckinService_ListAndProgress(t *testing.T) {
	svc := newCheckinSvc()

	tasks, err := svc.ListTasks()
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) == 0 {
		t.Fatal("期望有示例任务")
	}

	p, err := svc.TodayProgress()
	if err != nil {
		t.Fatalf("TodayProgress: %v", err)
	}
	if p.Total == 0 {
		t.Fatal("启用任务总数应大于 0")
	}
	if p.Done > p.Total {
		t.Fatalf("已完成 %d 不应超过总数 %d", p.Done, p.Total)
	}
}

func TestCheckinService_SetEnabledTogglesStatus(t *testing.T) {
	svc := newCheckinSvc()

	// 任务 6 为已暂停; 启用后应回到待执行。
	got, err := svc.SetEnabled("6", true)
	if err != nil {
		t.Fatalf("SetEnabled true: %v", err)
	}
	if !got.Enabled || got.Status != core.StatusWaiting {
		t.Fatalf("启用后应为 waiting+enabled, 实际 %+v", got)
	}

	// 再暂停应变 paused。
	got, err = svc.SetEnabled("6", false)
	if err != nil {
		t.Fatalf("SetEnabled false: %v", err)
	}
	if got.Enabled || got.Status != core.StatusPaused {
		t.Fatalf("暂停后应为 paused+disabled, 实际 %+v", got)
	}
}

// 编辑既有任务 (改时间/内容) 不应清零连续天数、上次执行日期、状态与启用开关 ——
// 这些运行时字段由调度器/表格开关管理, 编辑表单从存量记录继承。
func TestCheckinService_SaveTaskPreservesRuntimeFields(t *testing.T) {
	repo := storage.NewMemory()
	sched := core.NewScheduler(repo, core.SingleResolver{Client: telegram.NewStub()})
	svc := NewCheckinService(repo, sched, func() string { return "test-acct" })

	orig := core.CheckinTask{
		ID: "edit-1", PeerID: 42, Title: "测试群", Kind: core.KindGroup,
		Status: core.StatusDone, Time: "09:00", Frequency: core.FreqDaily,
		LangCode: "zh", Message: "/checkin", Streak: 7, Enabled: true,
		LastRunDate: "2026-06-05", LastSuccessDate: "2026-06-05",
	}
	if err := repo.SaveTask(orig); err != nil {
		t.Fatalf("准备数据: %v", err)
	}

	// 模拟编辑表单提交: 改时间与内容, 运行时字段被表单填成默认/空值。
	edit := orig
	edit.Time = "21:30"
	edit.Message = "/sign"
	edit.Streak = 0
	edit.Status = core.StatusWaiting
	edit.Enabled = false
	edit.LastRunDate = ""
	edit.LastSuccessDate = ""
	if err := svc.SaveTask(edit); err != nil {
		t.Fatalf("SaveTask 编辑: %v", err)
	}

	got, err := repo.Task("edit-1")
	if err != nil {
		t.Fatalf("读取: %v", err)
	}
	if got.Time != "21:30" || got.Message != "/sign" {
		t.Errorf("可编辑字段应更新, 实际 time=%q message=%q", got.Time, got.Message)
	}
	if got.Streak != 7 {
		t.Errorf("连续天数应保留为 7, 实际 %d", got.Streak)
	}
	if got.LastRunDate != "2026-06-05" {
		t.Errorf("上次执行日期应保留, 实际 %q", got.LastRunDate)
	}
	if got.LastSuccessDate != "2026-06-05" {
		t.Errorf("上次成功日期应保留 (否则编辑即重数连续天数), 实际 %q", got.LastSuccessDate)
	}
	if got.Status != core.StatusDone || !got.Enabled {
		t.Errorf("状态与启用应保留 (done+enabled), 实际 status=%q enabled=%v", got.Status, got.Enabled)
	}
	if got.NextRunAt == 0 {
		t.Error("应重算 NextRunAt")
	}
}

func TestCheckinService_RunNow(t *testing.T) {
	svc := newCheckinSvc()

	log, err := svc.RunNow("1")
	if err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	if !log.OK { // 桩客户端发送恒成功
		t.Fatalf("桩客户端应签到成功, 实际 err=%q", log.Err)
	}

	logs, err := svc.Logs("1")
	if err != nil {
		t.Fatalf("Logs: %v", err)
	}
	if len(logs) == 0 {
		t.Fatal("RunNow 后应有一条日志")
	}
}

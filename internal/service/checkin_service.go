// Package service 是应用层: 这里的每个 *Service 都会被 main.go 注册为
// 一个 Wails application.Service, 成为前端唯一的调用入口。
// Service 只做编排, 具体能力委托给 core 的端口 (由 infra 实现)。
package service

import (
	"context"
	"fmt"
	"time"

	"github.com/x-haose/tg-checkin/internal/core"
)

// CheckinService 暴露签到任务的增删改查、立即执行与日志查询。
// 列表/进度/日志均为工作区视角 (只看当前账号); 调度执行不受影响 (按任务账号路由)。
type CheckinService struct {
	repo  core.Repository
	sched *core.Scheduler
	// currentAccount 返回当前账号 ID (main 注入 AccountHub.ID)。
	currentAccount func() string
}

// NewCheckinService 构造 CheckinService。
func NewCheckinService(repo core.Repository, sched *core.Scheduler, currentAccount func() string) *CheckinService {
	return &CheckinService{repo: repo, sched: sched, currentAccount: currentAccount}
}

// Progress 是当日签到进度, 供概览页展示。
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// ListTasks 返回当前账号的签到任务 (工作区视角)。
func (s *CheckinService) ListTasks() ([]core.CheckinTask, error) {
	return s.repo.TasksByAccount(s.currentAccount())
}

// GetTask 按 ID 返回单个任务。
func (s *CheckinService) GetTask(id string) (core.CheckinTask, error) {
	return s.repo.Task(id)
}

// SaveTask 新建或更新任务。
// 在持久化前校验配置, 并 (重新) 计算下次执行时刻, 使 NextRunAt 始终是单一可信源。
//
// 编辑既有任务时, 连续天数 / 上次执行日期 / 状态 / 启用开关均由调度器与表格开关管理,
// 不由编辑表单拥有 —— 故从存量记录继承这些运行时字段, 避免编辑时间或内容把它们清零。
func (s *CheckinService) SaveTask(t core.CheckinTask) error {
	if err := t.Validate(); err != nil {
		return fmt.Errorf("任务配置无效: %w", err)
	}
	if t.AccountID == "" {
		t.AccountID = s.currentAccount() // 新任务归属当前账号 (调度器按账号路由, 不能落空)
	}
	if existing, err := s.repo.Task(t.ID); err == nil {
		t.Streak = existing.Streak
		t.LastRunDate = existing.LastRunDate
		t.LastSuccessDate = existing.LastSuccessDate // 漏继承会让编辑一次任务就把连续天数重数
		t.Status = existing.Status
		t.Enabled = existing.Enabled
	} else if t.Status == "" {
		t.Status = core.StatusWaiting
	}
	// 时间/频率可能在新建或编辑时变化, 据此重算下次计划执行时刻。
	t.NextRunAt = core.NextRunAt(t, time.Now())
	return s.repo.SaveTask(t)
}

// DeleteTask 删除任务。
func (s *CheckinService) DeleteTask(id string) error {
	return s.repo.DeleteTask(id)
}

// SetEnabled 启用/暂停任务, 并同步状态。
func (s *CheckinService) SetEnabled(id string, enabled bool) (core.CheckinTask, error) {
	t, err := s.repo.Task(id)
	if err != nil {
		return core.CheckinTask{}, fmt.Errorf("查找任务失败: %w", err)
	}
	t.Enabled = enabled
	switch {
	case !enabled:
		t.Status = core.StatusPaused
	case t.Status == core.StatusPaused:
		t.Status = core.StatusWaiting
		// 重新启用: 重算下次执行时刻, 避免沿用暂停前的陈旧值。
		t.NextRunAt = core.NextRunAt(t, time.Now())
	}
	if err := s.repo.SaveTask(t); err != nil {
		return core.CheckinTask{}, fmt.Errorf("保存任务失败: %w", err)
	}
	return t, nil
}

// RunNow 立即执行一次签到。
func (s *CheckinService) RunNow(id string) (core.RunLog, error) {
	return s.sched.RunNow(context.Background(), id)
}

// Logs 返回某任务的执行记录 (最近在前)。
func (s *CheckinService) Logs(id string) ([]core.RunLog, error) {
	return s.repo.Logs(id)
}

// RecentLogs 返回全局最近 limit 条执行记录 (跨任务, 带任务标题), 供日志页展示。
func (s *CheckinService) RecentLogs(limit int) ([]core.LogEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	return s.repo.RecentLogs(s.currentAccount(), limit)
}

// History 返回最近 days 天按天聚合的签到统计 (概览热力图用)。
func (s *CheckinService) History(days int) ([]core.DayStat, error) {
	if days <= 0 {
		days = 14
	}
	since := time.Now().AddDate(0, 0, -days).Unix()
	return s.repo.DailyStats(s.currentAccount(), since)
}

// TodayProgress 统计当日已完成 / 启用总数。
func (s *CheckinService) TodayProgress() (Progress, error) {
	tasks, err := s.repo.TasksByAccount(s.currentAccount())
	if err != nil {
		return Progress{}, fmt.Errorf("读取任务失败: %w", err)
	}
	today := time.Now().Format("2006-01-02")
	var p Progress
	for _, t := range tasks {
		if !t.Enabled {
			continue
		}
		p.Total++
		// 以持久化的 LastRunDate 判断 "今日已完成", 不依赖跨天重置的时机,
		// 重启后也准确 (status 可能尚未被 tick 复位)。
		if t.LastRunDate == today && t.Status == core.StatusDone {
			p.Done++
		}
	}
	return p, nil
}

// Package storage 提供 core.Repository 的实现。
// 当前为进程内内存实现, 后续可替换为 SQLite (modernc.org/sqlite) 而不改动调用方。
package storage

import (
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/x-haose/tg-checkin/internal/core"
)

// ErrNotFound 在按 ID 找不到任务时返回。
var ErrNotFound = errors.New("记录不存在")

// Memory 是线程安全的内存仓库。
type Memory struct {
	mu       sync.RWMutex
	tasks    map[string]core.CheckinTask
	order    []string // 维持插入顺序, 列表稳定
	logs     []core.RunLog
	accounts []core.StoredAccount
}

// NewMemory 创建内存仓库并填充示例数据 (开发期占位, 接入真实 TG 后移除 seed)。
func NewMemory() *Memory {
	m := &Memory{tasks: map[string]core.CheckinTask{}}
	for _, t := range seed() {
		m.tasks[t.ID] = t
		m.order = append(m.order, t.ID)
	}
	return m
}

func (m *Memory) Tasks() ([]core.CheckinTask, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]core.CheckinTask, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, m.tasks[id])
	}
	return out, nil
}

func (m *Memory) Task(id string) (core.CheckinTask, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tasks[id]
	if !ok {
		return core.CheckinTask{}, ErrNotFound
	}
	return t, nil
}

func (m *Memory) SaveTask(t core.CheckinTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tasks[t.ID]; !ok {
		m.order = append(m.order, t.ID)
	}
	m.tasks[t.ID] = t
	return nil
}

func (m *Memory) DeleteTask(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tasks[id]; !ok {
		return ErrNotFound
	}
	delete(m.tasks, id)
	for i, x := range m.order {
		if x == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	return nil
}

func (m *Memory) AppendLog(l core.RunLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = append(m.logs, l)
	return nil
}

func (m *Memory) Logs(taskID string) ([]core.RunLog, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]core.RunLog, 0)
	for _, l := range m.logs {
		if l.TaskID == taskID {
			out = append(out, l)
		}
	}
	// 最近的在前
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out, nil
}

func (m *Memory) RecentLogs(accountID string, limit int) ([]core.LogEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	sorted := make([]core.RunLog, 0, len(m.logs))
	for _, l := range m.logs {
		if accountID == "" || l.AccountID == accountID {
			sorted = append(sorted, l)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At > sorted[j].At })
	if len(sorted) > limit {
		sorted = sorted[:limit]
	}
	out := make([]core.LogEntry, 0, len(sorted))
	for _, l := range sorted {
		out = append(out, core.LogEntry{
			TaskID: l.TaskID, Title: m.tasks[l.TaskID].Title, At: l.At, OK: l.OK,
			Message: l.Message, Reply: l.Reply, Err: l.Err,
		})
	}
	return out, nil
}

func (m *Memory) DailyStats(accountID string, sinceUnix int64) ([]core.DayStat, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	byDay := map[string]*core.DayStat{}
	for _, l := range m.logs {
		if l.At < sinceUnix {
			continue
		}
		if accountID != "" && l.AccountID != accountID {
			continue
		}
		day := time.Unix(l.At, 0).Format("2006-01-02")
		s := byDay[day]
		if s == nil {
			s = &core.DayStat{Date: day}
			byDay[day] = s
		}
		s.Total++
		if l.OK {
			s.OK++
		}
	}
	out := make([]core.DayStat, 0, len(byDay))
	for _, s := range byDay {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func (m *Memory) TasksByAccount(accountID string) ([]core.CheckinTask, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]core.CheckinTask, 0, len(m.order))
	for _, id := range m.order {
		if t := m.tasks[id]; t.AccountID == accountID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *Memory) DeleteTasksByAccount(accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.order[:0]
	for _, id := range m.order {
		if m.tasks[id].AccountID == accountID {
			delete(m.tasks, id)
		} else {
			kept = append(kept, id)
		}
	}
	m.order = kept
	return nil
}

// ---- 多账号身份列表 ----

func (m *Memory) StoredAccounts() ([]core.StoredAccount, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]core.StoredAccount, len(m.accounts))
	copy(out, m.accounts)
	return out, nil
}

func (m *Memory) SaveStoredAccount(a core.StoredAccount) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, x := range m.accounts {
		if x.ID == a.ID {
			m.accounts[i] = a
			return nil
		}
	}
	m.accounts = append(m.accounts, a)
	return nil
}

func (m *Memory) DeleteStoredAccount(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, x := range m.accounts {
		if x.ID == id {
			m.accounts = append(m.accounts[:i], m.accounts[i+1:]...)
			return nil
		}
	}
	return nil
}

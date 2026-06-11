package telegram

import (
	"testing"
	"time"
)

// clearRetryBackoff: 失败次数越多, 冷却越久, 但封顶 30 分钟, 且不得因移位溢出回绕。
func TestClearRetryBackoff(t *testing.T) {
	tests := []struct {
		count int
		want  time.Duration
	}{
		{0, 30 * time.Second},   // 防御: <1 归一到 1
		{1, 30 * time.Second},   // 首次失败: 30s 后可重试
		{2, 60 * time.Second},   // 翻倍
		{3, 120 * time.Second},  // 翻倍
		{6, 16 * time.Minute},   // 30s<<5
		{7, 30 * time.Minute},   // 30s<<6 = 32min → 封顶
		{10, 30 * time.Minute},  // 封顶
		{100, 30 * time.Minute}, // 大数也不溢出, 仍封顶
	}
	for _, tt := range tests {
		if got := clearRetryBackoff(tt.count); got != tt.want {
			t.Errorf("clearRetryBackoff(%d) = %v, want %v", tt.count, got, tt.want)
		}
	}
}

// clearRetryReady: 无失败记录或冷却已到期 → 允许重试; 冷却中 → 拒绝。
func TestClearRetryReady(t *testing.T) {
	now := time.Unix(1000, 0)

	if !clearRetryReady(nil, now) {
		t.Error("无失败记录应允许重试")
	}
	if got := clearRetryReady("非法类型", now); !got {
		t.Error("无法识别的记录应保守允许重试")
	}
	cooling := clearFailState{count: 1, nextRetry: now.Add(time.Minute)}
	if clearRetryReady(cooling, now) {
		t.Error("冷却未到期不应重试")
	}
	expired := clearFailState{count: 3, nextRetry: now.Add(-time.Second)}
	if !clearRetryReady(expired, now) {
		t.Error("冷却到期应允许重试")
	}
}

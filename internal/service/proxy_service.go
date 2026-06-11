package service

import (
	"context"
	"fmt"

	"github.com/x-haose/tg-checkin/internal/core"
)

// ProxyApplier 是"把代理应用到连接"的最小接口 (telegram.Manager 广播到全部账号客户端)。
type ProxyApplier interface {
	SetProxy(ctx context.Context, proxyURL string) error
}

// ProxyService 暴露代理设置的读取与保存; 保存后即时应用 (重连, 多账号广播)。
type ProxyService struct {
	store core.ProxyStore
	tg    ProxyApplier
}

// NewProxyService 构造 ProxyService。
func NewProxyService(store core.ProxyStore, tg ProxyApplier) *ProxyService {
	return &ProxyService{store: store, tg: tg}
}

// Get 返回当前代理设置。
func (s *ProxyService) Get() (core.ProxyConfig, error) {
	return s.store.GetProxy()
}

// Save 持久化代理设置并立即应用到 TG 客户端。
func (s *ProxyService) Save(cfg core.ProxyConfig) error {
	if err := s.store.SaveProxy(cfg); err != nil {
		return fmt.Errorf("保存代理失败: %w", err)
	}
	if err := s.tg.SetProxy(context.Background(), cfg.URL()); err != nil {
		return fmt.Errorf("应用代理失败: %w", err)
	}
	return nil
}

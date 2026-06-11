package service

import (
	"context"
	"fmt"

	"github.com/x-haose/tg-checkin/internal/core"
)

// CredentialsApplier 是"把 API 凭据应用到连接"的最小接口 (telegram.Manager 广播)。
type CredentialsApplier interface {
	SetCredentials(ctx context.Context, appID int, appHash string) error
}

// CredentialsService 暴露 Telegram API 凭据的读取与保存; 保存后即时应用 (重连)。
type CredentialsService struct {
	store core.CredentialStore
	tg    CredentialsApplier
}

// NewCredentialsService 构造 CredentialsService。
func NewCredentialsService(store core.CredentialStore, tg CredentialsApplier) *CredentialsService {
	return &CredentialsService{store: store, tg: tg}
}

// Get 返回当前自定义凭据 (空 = 使用内置默认)。
func (s *CredentialsService) Get() (core.APICredentials, error) {
	return s.store.GetCredentials()
}

// Save 校验并持久化凭据, 然后用实际生效的凭据 (自定义或内置默认) 重连。
// 重连后若旧 session 在新 app_id 下失效, 客户端将判定未登录, 由前端登录门禁引导重新登录。
func (s *CredentialsService) Save(cfg core.APICredentials) error {
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("凭据无效: %w", err)
	}
	if err := s.store.SaveCredentials(cfg); err != nil {
		return fmt.Errorf("保存凭据失败: %w", err)
	}
	appID, appHash := cfg.Resolve()
	if err := s.tg.SetCredentials(context.Background(), appID, appHash); err != nil {
		return fmt.Errorf("应用凭据失败: %w", err)
	}
	return nil
}

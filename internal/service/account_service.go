package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/x-haose/tg-checkin/internal/core"
)

// AccountService 驱动 TG 登录流程并暴露当前账号状态。
type AccountService struct {
	tg   core.TgClient
	repo core.Repository
}

// NewAccountService 构造 AccountService。
func NewAccountService(tg core.TgClient, repo core.Repository) *AccountService {
	return &AccountService{tg: tg, repo: repo}
}

// Current 返回当前账号 (含登录阶段)。
func (s *AccountService) Current() (core.Account, error) {
	return s.tg.Account(context.Background())
}

// StartLogin 用手机号发起登录, 触发发送验证码。
func (s *AccountService) StartLogin(phone string) error {
	if phone == "" {
		return fmt.Errorf("手机号不能为空")
	}
	return s.tg.StartLogin(context.Background(), phone)
}

// SubmitCode 提交收到的验证码。
func (s *AccountService) SubmitCode(code string) (core.Account, error) {
	a, err := s.tg.SubmitCode(context.Background(), code)
	if err != nil {
		return core.Account{}, fmt.Errorf("验证码校验失败: %w", err)
	}
	// 账号缓存写失败不阻断登录 (启动时会从 TG 重新探测), 但必须留痕。
	if err := s.repo.SaveAccount(a); err != nil {
		slog.Error("登录成功但账号缓存写入失败", "err", err)
	}
	return a, nil
}

// SubmitPassword 提交两步验证密码。
func (s *AccountService) SubmitPassword(password string) (core.Account, error) {
	a, err := s.tg.SubmitPassword(context.Background(), password)
	if err != nil {
		return core.Account{}, fmt.Errorf("两步验证失败: %w", err)
	}
	if err := s.repo.SaveAccount(a); err != nil {
		slog.Error("登录成功但账号缓存写入失败", "err", err)
	}
	return a, nil
}

// Logout 退出登录。
func (s *AccountService) Logout() error {
	if err := s.tg.Logout(context.Background()); err != nil {
		return fmt.Errorf("退出登录失败: %w", err)
	}
	return s.repo.SaveAccount(core.Account{Stage: core.StageLoggedOut})
}

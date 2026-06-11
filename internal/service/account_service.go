package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/x-haose/tg-checkin/internal/core"
	"github.com/x-haose/tg-checkin/internal/infra/telegram"
)

// AccountService 管理多账号 (列表/切换/添加/删除) 并驱动当前账号的 TG 登录流程。
// 登录态一律实时探测客户端; accounts 表只存身份 (ID/手机号/显示名)。
type AccountService struct {
	hub     *AccountHub
	manager *telegram.Manager
	repo    core.Repository
}

// NewAccountService 构造 AccountService。
func NewAccountService(hub *AccountHub, manager *telegram.Manager, repo core.Repository) *AccountService {
	return &AccountService{hub: hub, manager: manager, repo: repo}
}

// AccountView 是账号列表项 (含是否当前选中)。
type AccountView struct {
	ID          string `json:"id"`
	Phone       string `json:"phone"`
	DisplayName string `json:"displayName"`
	Current     bool   `json:"current"`
}

// List 返回全部账号 (按添加顺序, 标记当前选中)。
// 身份缺失的存量账号 (登录早于多账号功能, 没走过 completeIdentity) 顺带从
// 在线客户端探测补全 —— 连上后 Account() 是本地状态读取, 短超时不阻塞弹层。
func (s *AccountService) List() ([]AccountView, error) {
	accs, err := s.repo.StoredAccounts()
	if err != nil {
		return nil, err
	}
	cur := s.hub.ID()
	out := make([]AccountView, 0, len(accs))
	for _, a := range accs {
		if a.DisplayName == "" && a.Phone == "" {
			if c, ok := s.manager.Get(a.ID); ok {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				if acc, err := c.Account(ctx); err == nil && acc.Stage == core.StageAuthorized {
					a.Phone, a.DisplayName = acc.Phone, acc.DisplayName
					if err := s.repo.SaveStoredAccount(a); err != nil {
						slog.Warn("补全账号身份: 保存失败", "account", a.ID, "err", err)
					}
				}
				cancel()
			}
		}
		out = append(out, AccountView{
			ID: a.ID, Phone: a.Phone, DisplayName: a.DisplayName, Current: a.ID == cur,
		})
	}
	return out, nil
}

// Current 返回当前账号状态 (含登录阶段), 驱动前端登录门禁。
func (s *AccountService) Current() (core.Account, error) {
	c, err := s.hub.Client()
	if err != nil {
		return core.Account{}, err
	}
	return c.Account(context.Background())
}

// CurrentID 返回当前账号 ID (前端头像 URL 等用)。
func (s *AccountService) CurrentID() string { return s.hub.ID() }

// Switch 切换当前账号 (工作区视角: 任务/会话/头像随之切换; 不影响后台调度)。
func (s *AccountService) Switch(id string) (core.Account, error) {
	if err := s.hub.Set(id); err != nil {
		return core.Account{}, err
	}
	return s.Current()
}

// Add 新建一个账号 (占位入库 + 打开客户端 + 切换过去), 返回其 ID。
// 前端随后走标准登录流程; 中途放弃调用 Remove 清理。
func (s *AccountService) Add() (string, error) {
	id := core.NewAccountID()
	if err := s.repo.SaveStoredAccount(core.StoredAccount{ID: id, CreatedAt: time.Now().Unix()}); err != nil {
		return "", err
	}
	if _, err := s.manager.Open(id); err != nil {
		_ = s.repo.DeleteStoredAccount(id)
		return "", err
	}
	if err := s.hub.Set(id); err != nil {
		return "", err
	}
	return id, nil
}

// Remove 删除账号: 登出 (撤销 TG 授权, 尽力而为) + 关停客户端 + 删数据目录
// + 删其全部任务/账号记录。删的是当前账号时切换到剩余首个; 删光则新建占位。
func (s *AccountService) Remove(id string) error {
	if c, ok := s.manager.Get(id); ok {
		if err := c.Logout(context.Background()); err != nil {
			slog.Warn("删除账号: 登出失败 (继续删除)", "account", id, "err", err)
		}
	}
	if err := s.manager.Remove(id, true); err != nil {
		slog.Warn("删除账号: 清理数据目录失败 (继续)", "account", id, "err", err)
	}
	if err := s.repo.DeleteTasksByAccount(id); err != nil {
		return fmt.Errorf("删除账号任务失败: %w", err)
	}
	if err := s.repo.DeleteStoredAccount(id); err != nil {
		return err
	}
	if s.hub.ID() != id {
		return nil
	}
	// 删的是当前账号: 切到剩余首个; 删光则新建占位 (app 始终有一个"当前账号")。
	accs, err := s.repo.StoredAccounts()
	if err != nil {
		return err
	}
	if len(accs) == 0 {
		_, err := s.Add()
		return err
	}
	if _, err := s.manager.Open(accs[0].ID); err != nil {
		return err
	}
	return s.hub.Set(accs[0].ID)
}

// ---- 当前账号的登录流程 ----

// StartLogin 用手机号发起登录, 触发发送验证码。
func (s *AccountService) StartLogin(phone string) error {
	if phone == "" {
		return fmt.Errorf("手机号不能为空")
	}
	c, err := s.hub.Client()
	if err != nil {
		return err
	}
	return c.StartLogin(context.Background(), phone)
}

// SubmitCode 提交收到的验证码。
func (s *AccountService) SubmitCode(code string) (core.Account, error) {
	c, err := s.hub.Client()
	if err != nil {
		return core.Account{}, err
	}
	a, err := c.SubmitCode(context.Background(), code)
	if err != nil {
		return core.Account{}, fmt.Errorf("验证码校验失败: %w", err)
	}
	s.completeIdentity(a)
	return a, nil
}

// SubmitPassword 提交两步验证密码。
func (s *AccountService) SubmitPassword(password string) (core.Account, error) {
	c, err := s.hub.Client()
	if err != nil {
		return core.Account{}, err
	}
	a, err := c.SubmitPassword(context.Background(), password)
	if err != nil {
		return core.Account{}, fmt.Errorf("两步验证失败: %w", err)
	}
	s.completeIdentity(a)
	return a, nil
}

// Logout 退出当前账号的登录 (保留账号记录与任务; 彻底移除用 Remove)。
func (s *AccountService) Logout() error {
	c, err := s.hub.Client()
	if err != nil {
		return err
	}
	if err := c.Logout(context.Background()); err != nil {
		return fmt.Errorf("退出登录失败: %w", err)
	}
	return nil
}

// completeIdentity 登录成功后把手机号/显示名补进账号记录 (列表展示用)。
func (s *AccountService) completeIdentity(a core.Account) {
	if a.Stage != core.StageAuthorized {
		return
	}
	accs, err := s.repo.StoredAccounts()
	if err != nil {
		slog.Warn("补全账号身份: 读取列表失败", "err", err)
		return
	}
	cur := s.hub.ID()
	for _, sa := range accs {
		if sa.ID != cur {
			continue
		}
		sa.Phone = a.Phone
		sa.DisplayName = a.DisplayName
		if err := s.repo.SaveStoredAccount(sa); err != nil {
			slog.Warn("补全账号身份: 保存失败", "account", cur, "err", err)
		}
		return
	}
}

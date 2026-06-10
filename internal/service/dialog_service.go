package service

import (
	"context"

	"github.com/x-haose/tg-checkin/internal/core"
)

// DialogService 暴露当前账号下可作为签到目标的会话列表。
type DialogService struct {
	tg core.TgClient
}

// NewDialogService 构造 DialogService。
func NewDialogService(tg core.TgClient) *DialogService {
	return &DialogService{tg: tg}
}

// List 返回全部会话 (群组+频道+机器人, 已按 peerId 去重), 供新建签到选择。
func (s *DialogService) List() ([]core.Dialog, error) {
	return s.tg.Dialogs(context.Background())
}

// Refresh 强制重新拉取会话列表 (绕过缓存), 供用户中途建群/进群后主动同步。
func (s *DialogService) Refresh() ([]core.Dialog, error) {
	return s.tg.RefreshDialogs(context.Background())
}

// Folders 返回 Telegram 聊天文件夹, 供选择器按文件夹筛选。
func (s *DialogService) Folders() ([]core.Folder, error) {
	return s.tg.Folders(context.Background())
}

// Topics 返回某 forum 群的话题列表。
func (s *DialogService) Topics(peerID int64) ([]core.Topic, error) {
	return s.tg.Topics(context.Background(), peerID)
}

// Resolve 按 @username 解析机器人/频道/群, 供选择器添加不在最近会话里的目标。
func (s *DialogService) Resolve(username string) (core.Dialog, error) {
	return s.tg.ResolvePeer(context.Background(), username)
}

// ListGroups 返回群组与频道。
func (s *DialogService) ListGroups() ([]core.Dialog, error) {
	return s.filter(core.KindGroup, core.KindChannel)
}

// ListBots 返回机器人。
func (s *DialogService) ListBots() ([]core.Dialog, error) {
	return s.filter(core.KindBot)
}

func (s *DialogService) filter(kinds ...core.DialogKind) ([]core.Dialog, error) {
	all, err := s.tg.Dialogs(context.Background())
	if err != nil {
		return nil, err
	}
	keep := map[core.DialogKind]bool{}
	for _, k := range kinds {
		keep[k] = true
	}
	out := make([]core.Dialog, 0, len(all))
	for _, d := range all {
		if keep[d.Kind] {
			out = append(out, d)
		}
	}
	return out, nil
}

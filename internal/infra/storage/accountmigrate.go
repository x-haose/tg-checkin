package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/x-haose/tg-checkin/internal/core"
)

// MigrateToAccountsLayout 把旧单账号文件布局迁移到多账号布局 (一次性, 幂等):
//
//	<dataDir>/session.json|peers.json|dialogs.json|avatars/  →  <dataDir>/accounts/<新ID>/...
//
// 并写入 accounts 表 + 回填 tasks/run_logs 的空 account_id。
// 根目录没有 session.json 时为 no-op (新装用户 / 已迁移过)。
// 返回 (新账号 ID, 是否执行了迁移)。
func MigrateToAccountsLayout(dataDir string, repo *SQLite) (string, bool, error) {
	legacySession := filepath.Join(dataDir, "session.json")
	if _, err := os.Stat(legacySession); errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	} else if err != nil {
		return "", false, fmt.Errorf("检查旧布局失败: %w", err)
	}

	id := core.NewAccountID()
	dir := filepath.Join(dataDir, "accounts", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, fmt.Errorf("创建账号目录失败: %w", err)
	}
	// 逐项搬运 (均为同卷 rename, 原子且快; 不存在的跳过)。
	for _, name := range []string{"session.json", "peers.json", "dialogs.json", "avatars"} {
		src := filepath.Join(dataDir, name)
		if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := os.Rename(src, filepath.Join(dir, name)); err != nil {
			return "", false, fmt.Errorf("迁移 %s 失败: %w", name, err)
		}
	}
	// 身份入库 (phone/display_name 待客户端连上探测到后由上层补全)。
	if err := repo.SaveStoredAccount(core.StoredAccount{ID: id, CreatedAt: time.Now().Unix()}); err != nil {
		return "", false, err
	}
	// 既有任务/日志全部归属该账号。
	if err := repo.BackfillAccountID(id); err != nil {
		return "", false, err
	}
	return id, true, nil
}

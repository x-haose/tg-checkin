package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/x-haose/tg-checkin/internal/core"
)

// FileCredentialStore 把 Telegram API 凭据存到一个 JSON 文件, 实现 core.CredentialStore。
type FileCredentialStore struct {
	path string
}

// NewFileCredentialStore 创建文件凭据存储。
func NewFileCredentialStore(path string) *FileCredentialStore {
	return &FileCredentialStore{path: path}
}

func (s *FileCredentialStore) GetCredentials() (core.APICredentials, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return core.APICredentials{}, nil // 没配过 = 用内置默认
	}
	if err != nil {
		return core.APICredentials{}, fmt.Errorf("读取凭据配置失败: %w", err)
	}
	var c core.APICredentials
	if err := json.Unmarshal(b, &c); err != nil {
		return core.APICredentials{}, fmt.Errorf("解析凭据配置失败: %w", err)
	}
	return c, nil
}

func (s *FileCredentialStore) SaveCredentials(c core.APICredentials) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化凭据配置失败: %w", err)
	}
	if err := os.WriteFile(s.path, b, 0o600); err != nil {
		return fmt.Errorf("写入凭据配置失败: %w", err)
	}
	return nil
}

var _ core.CredentialStore = (*FileCredentialStore)(nil)

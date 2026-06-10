// Package config 持久化应用级设置 (当前为代理) 到 JSON 文件。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/x-haose/tg-checkin/internal/core"
)

// FileProxyStore 把代理设置存到一个 JSON 文件, 实现 core.ProxyStore。
type FileProxyStore struct {
	path string
}

// NewFileProxyStore 创建文件代理存储。
func NewFileProxyStore(path string) *FileProxyStore {
	return &FileProxyStore{path: path}
}

func (s *FileProxyStore) GetProxy() (core.ProxyConfig, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return core.ProxyConfig{}, nil // 没配过 = 直连
	}
	if err != nil {
		return core.ProxyConfig{}, fmt.Errorf("读取代理配置失败: %w", err)
	}
	var c core.ProxyConfig
	if err := json.Unmarshal(b, &c); err != nil {
		return core.ProxyConfig{}, fmt.Errorf("解析代理配置失败: %w", err)
	}
	return c, nil
}

func (s *FileProxyStore) SaveProxy(c core.ProxyConfig) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化代理配置失败: %w", err)
	}
	if err := os.WriteFile(s.path, b, 0o600); err != nil {
		return fmt.Errorf("写入代理配置失败: %w", err)
	}
	return nil
}

var _ core.ProxyStore = (*FileProxyStore)(nil)

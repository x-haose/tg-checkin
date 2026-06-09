package core

import (
	"errors"
	"fmt"
	"regexp"
)

// 内置的 Telegram Desktop 公开凭据 (与 tdl 同源, 开箱即用)。
// 全球共享 → 易被 FLOOD_WAIT 限流; 用户可在设置里填自己的 app_id/api_hash 独享。
const (
	DefaultAppID   = 2040
	DefaultAppHash = "b18441a1ff607e10a989891a5462e627"
)

// apiHashPattern 是 Telegram api_hash 的格式: 32 位十六进制。
var apiHashPattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// APICredentials 是 Telegram 应用凭据 (app_id / api_hash)。
// 两者皆零值 = 未自定义, 使用内置默认。json tag 决定前端字段名。
type APICredentials struct {
	AppID   int    `json:"appId"`
	AppHash string `json:"appHash"`
}

// IsCustom 表示用户填写了自定义凭据 (而非使用内置默认)。
func (c APICredentials) IsCustom() bool {
	return c.AppID != 0 || c.AppHash != ""
}

// Resolve 返回实际生效的 (appID, appHash): 自定义则用自定义, 否则用内置默认。
func (c APICredentials) Resolve() (int, string) {
	if c.IsCustom() {
		return c.AppID, c.AppHash
	}
	return DefaultAppID, DefaultAppHash
}

// Validate 在系统边界校验凭据。空凭据 (用默认) 合法; 一旦填写则两者都须有效。
func (c APICredentials) Validate() error {
	if !c.IsCustom() {
		return nil // 留空 = 用内置默认
	}
	if c.AppID <= 0 {
		return errors.New("app_id 必须为正整数")
	}
	if !apiHashPattern.MatchString(c.AppHash) {
		return fmt.Errorf("api_hash 格式非法 (应为 32 位十六进制): %q", c.AppHash)
	}
	return nil
}

// CredentialStore 持久化 Telegram API 凭据。
type CredentialStore interface {
	GetCredentials() (APICredentials, error)
	SaveCredentials(APICredentials) error
}

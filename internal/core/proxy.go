package core

import (
	"net"
	"net/url"
	"strconv"
)

// ProxyConfig 是代理设置 (当前支持 SOCKS5)。
type ProxyConfig struct {
	Enabled  bool   `json:"enabled"`
	Type     string `json:"type"` // socks5
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// URL 返回可用于拨号的代理 URL; 未启用或不完整时返回空串 (表示直连)。
func (p ProxyConfig) URL() string {
	if !p.Enabled || p.Host == "" || p.Port == 0 {
		return ""
	}
	scheme := p.Type
	if scheme == "" {
		scheme = "socks5"
	}
	u := url.URL{Scheme: scheme, Host: net.JoinHostPort(p.Host, strconv.Itoa(p.Port))}
	if p.Username != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	return u.String()
}

// ProxyStore 持久化代理设置。
type ProxyStore interface {
	GetProxy() (ProxyConfig, error)
	SaveProxy(ProxyConfig) error
}

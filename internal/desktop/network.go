package desktop

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yueli-games/majsoul-go"
	"golang.org/x/net/http/httpproxy"
)

type networkMode string

const (
	systemMode networkMode = "system"
	directMode networkMode = "direct"
	customMode networkMode = "custom"
)

type networkPreferences struct {
	Mode    networkMode `json:"mode"`
	Address string      `json:"address,omitempty"`
}

var (
	errNetworkSettings = errors.New("无法读取网络设置，请重新选择连接方式并保存")
	errProxyAddress    = errors.New("请填写 HTTP 或 SOCKS5 代理的主机和端口，不含账号、密码或路径")
	errSystemProxy     = errors.New("无法读取系统代理，请检查系统设置或选择其他连接方式")
	errAutoProxy       = errors.New("暂不支持自动代理脚本，请手动填写代理地址或选择直连")
	errNetworkConflict = errors.New("另一窗口已修改网络设置，请重新打开后确认")
)

func (p networkPreferences) normalized() (networkPreferences, error) {
	switch p.Mode {
	case directMode, systemMode:
		if p.Address != "" {
			return networkPreferences{}, errProxyAddress
		}
	case customMode:
		u, err := parseProxy(p.Address, false)
		if err != nil {
			return networkPreferences{}, err
		}
		p.Address = u.String()
	default:
		return networkPreferences{}, errNetworkSettings
	}
	return p, nil
}

// Do not let net/url errors, possibly containing pasted secrets, reach the UI.
func parseProxy(value string, fromSystem bool) (*url.URL, error) {
	raw := strings.TrimSpace(value)
	if raw == "" || len(raw) > 512 || strings.ContainsAny(raw, "\r\n\t#\\") {
		return nil, errProxyAddress
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil && !fromSystem || (u.Path != "" && u.Path != "/") ||
		u.Opaque != "" || u.ForceQuery || u.RawQuery != "" || u.RawPath != "" || strings.Contains(u.Host, "%") {
		return nil, errProxyAddress
	}
	if u.Scheme == "socks5h" && fromSystem {
		u.Scheme = "socks5"
	}
	if u.Scheme != "http" && u.Scheme != "socks5" {
		return nil, errProxyAddress
	}
	host := u.Hostname()
	if net.ParseIP(host) == nil {
		if len(host) > 253 {
			return nil, errProxyAddress
		}
		for _, part := range strings.Split(host, ".") {
			if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
				return nil, errProxyAddress
			}
			for _, r := range part {
				if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
					return nil, errProxyAddress
				}
			}
		}
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 {
		return nil, errProxyAddress
	}
	u.Path = ""
	return u, nil
}

func (m Manager) networkSettings() (networkPreferences, error) {
	p, err := readJSON(filepath.Join(m.Dir, "desktop-network.json"), networkPreferences{Mode: systemMode})
	if err == nil {
		if valid, e := p.normalized(); e == nil {
			return valid, nil
		}
	}
	return networkPreferences{}, errNetworkSettings
}

// Save only the network preferences, without modifying the scheduler. A
// concurrent login/reward run must finish with the transport it started on.
func (m Manager) saveNetwork(base, next networkPreferences) (networkPreferences, error) {
	next, err := next.normalized()
	if err != nil {
		return base, err
	}
	unlock, err := m.acquire()
	if err != nil {
		return base, err
	}
	defer unlock()
	current, readErr := m.networkSettings()
	if readErr != nil && base.Mode != "" {
		return base, readErr
	}
	if current != base && current != next {
		return base, errNetworkConflict
	}
	if err := jsonSave(filepath.Join(m.Dir, "desktop-network.json"), next); err != nil {
		return base, errors.New("网络设置未保存，请检查本机目录权限")
	}
	return next, nil
}

type proxySelector func(*http.Request) (*url.URL, error)

func (p networkPreferences) proxy(ctx context.Context) (proxySelector, error) {
	switch p.Mode {
	case directMode:
		return nil, nil
	case customMode:
		u, err := parseProxy(p.Address, false)
		if err != nil {
			return nil, err
		}
		return http.ProxyURL(u), nil
	case systemMode:
		cfg := httpproxy.FromEnvironment()
		address := cfg.HTTPSProxy
		for _, key := range []string{"ALL_PROXY", "all_proxy"} {
			if address == "" {
				address = os.Getenv(key)
			}
		}
		if address == "" {
			var bypass string
			var err error
			address, bypass, err = platformProxy(ctx)
			if err != nil {
				return nil, err
			}
			if bypass != "" {
				cfg.NoProxy += "," + bypass
			}
		}
		if address == "" {
			return nil, nil
		}
		u, err := parseProxy(address, true)
		if err != nil {
			return nil, errSystemProxy
		}
		cfg.HTTPSProxy = u.String()
		selectProxy := cfg.ProxyFunc()
		return func(r *http.Request) (*url.URL, error) { return selectProxy(r.URL) }, nil
	default:
		return nil, errNetworkSettings
	}
}

func (m Manager) gameNetwork(ctx context.Context) (gatewayAccess, error) {
	p, err := m.networkSettings()
	if err != nil {
		return gatewayAccess{}, err
	}
	return p.network(ctx)
}

func (p networkPreferences) network(ctx context.Context) (gatewayAccess, error) {
	proxy, err := p.proxy(ctx)
	if err != nil {
		return gatewayAccess{}, err
	}
	return gatewayAccess{majsoul.NewNetwork(majsoul.NetworkOptions{Proxy: proxy})}, nil
}

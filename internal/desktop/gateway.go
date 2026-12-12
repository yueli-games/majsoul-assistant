package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const origin = "https://game.maj-soul.com"
const version = "0.16.299"
const pkg = "4.0.51"

var webVersion = regexp.MustCompile("^[0-9]+\\.[0-9]+\\.[0-9]+\\.w$")
var pinnedPkg = regexp.MustCompile("productVersion\\s*:\\s*[\"']4\\.0\\.51[\"']")

func trusted(raw, scheme string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != scheme || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") || !(u.Hostname() == "maj-soul.com" || strings.HasSuffix(u.Hostname(), ".maj-soul.com")) {
		return nil, errors.New("未识别的雀魂服务地址")
	}
	return u, nil
}

var web = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type publicHTTPError struct{ status int }

func (e *publicHTTPError) Error() string {
	return fmt.Sprintf("公开配置返回 HTTP %d", e.status)
}

func public(ctx context.Context, raw string) ([]byte, error) {
	u, e := trusted(raw, "https")
	if e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if e != nil {
		return nil, e
	}
	res, e := web.Do(req)
	if e != nil {
		return nil, fmt.Errorf("读取雀魂公开配置失败: %w", e)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, &publicHTTPError{status: res.StatusCode}
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, (16<<20)+1))
	if e != nil {
		return nil, e
	}
	if len(b) > 16<<20 {
		return nil, errors.New("公开配置太大")
	}
	return b, nil
}
func publicJSON(ctx context.Context, raw string, v any) error {
	b, e := public(ctx, raw)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}

type route struct {
	ID            string
	SSL           bool
	State, Domain string
}

type gatewayConfig struct{ version, url string }
type discoveryCache struct {
	mu      sync.Mutex
	value   gatewayConfig
	expires time.Time
	running chan struct{}
}

const configFreshness = 5 * time.Minute

// The persistent cache contains only a public version and HTTPS gateway.
type storedGateway struct {
	Version, URL, Package string
	Checked               time.Time
}

func gatewayCacheFile() string {
	root, e := os.UserCacheDir()
	if e != nil {
		return ""
	}
	return filepath.Join(root, "majsoul-assistant", "gateway-v1.json")
}
func readCachedGateway(path string, now time.Time) (gatewayConfig, bool) {
	if path == "" {
		return gatewayConfig{}, false
	}
	f, e := os.Open(path)
	if e != nil {
		return gatewayConfig{}, false
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || len(b) > 4096 {
		return gatewayConfig{}, false
	}
	var v storedGateway
	if e = json.Unmarshal(b, &v); e != nil || v.Package != pkg || !webVersion.MatchString(v.Version) || v.Checked.After(now) || v.Checked.IsZero() {
		return gatewayConfig{}, false
	}
	if _, e = trusted(v.URL, "https"); e != nil {
		return gatewayConfig{}, false
	}
	return gatewayConfig{version: v.Version, url: v.URL}, true
}
func saveCachedGateway(path string, v gatewayConfig, now time.Time) {
	if path == "" {
		return
	}
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return
	}
	_ = jsonSave(path, storedGateway{Version: v.version, URL: v.url, Package: pkg, Checked: now})
}
func publicConfigForLogin(ctx context.Context) (gatewayConfig, error) {
	file := gatewayCacheFile()
	if v, ok := readCachedGateway(file, time.Now()); ok {
		return v, nil
	}
	return downloadGatewayConfig(ctx)
}

func downloadGatewayConfig(ctx context.Context) (gatewayConfig, error) {
	v, e := readGatewayConfig(ctx, true)
	if e == nil {
		saveCachedGateway(gatewayCacheFile(), v, time.Now())
	}
	return v, e
}

var versionedConfig discoveryCache

func renewGatewayConfig(ctx context.Context) (gatewayConfig, error) {
	versionedConfig.clear()
	if file := gatewayCacheFile(); file != "" {
		_ = os.Remove(file)
	}
	return versionedConfig.get(ctx, downloadGatewayConfig)
}

func (c *discoveryCache) get(ctx context.Context, load func(context.Context) (gatewayConfig, error)) (gatewayConfig, error) {
	for {
		c.mu.Lock()
		if time.Now().Before(c.expires) {
			v := c.value
			c.mu.Unlock()
			return v, nil
		}
		if pending := c.running; pending != nil {
			c.mu.Unlock()
			select {
			case <-pending:
			case <-ctx.Done():
				return gatewayConfig{}, ctx.Err()
			}
			continue
		}
		pending := make(chan struct{})
		c.running = pending
		c.mu.Unlock()
		v, e := load(ctx)
		c.mu.Lock()
		if e == nil {
			c.value = v
			c.expires = time.Now().Add(configFreshness)
		}
		c.running = nil
		close(pending)
		c.mu.Unlock()
		return v, e
	}
}
func (c *discoveryCache) clear() {
	c.mu.Lock()
	c.expires = time.Time{}
	c.mu.Unlock()
}

func readGatewayConfig(ctx context.Context, checkPackage bool) (gatewayConfig, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pkgCheck := make(chan error, 1)
	if checkPackage {
		go func() {
			b, e := public(ctx, origin+"/1/index.html")
			if e == nil && !pinnedPkg.Match(b) {
				e = errors.New("官方客户端版本已变化，未登录")
			}
			pkgCheck <- e
		}()
	}
	var v struct{ Version string }
	if e := publicJSON(ctx, origin+"/1/version.json", &v); e != nil {
		return gatewayConfig{}, e
	}
	if !webVersion.MatchString(v.Version) {
		return gatewayConfig{}, errors.New("未知网关版本")
	}
	var manifest struct {
		Res map[string]struct{ Prefix string }
	}
	if e := publicJSON(ctx, origin+"/1/resversion"+v.Version+".json", &manifest); e != nil {
		return gatewayConfig{}, e
	}
	pref := manifest.Res["config.json"].Prefix
	if len(pref) < 2 || pref[0] != 'v' || !webVersion.MatchString(pref[1:]) {
		return gatewayConfig{}, errors.New("未识别的配置版本")
	}
	var cfg struct {
		IP []struct {
			Name     string
			Gateways []struct{ URL string }
		}
	}
	if e := publicJSON(ctx, origin+"/1/"+pref+"/config.json", &cfg); e != nil {
		return gatewayConfig{}, e
	}
	for _, group := range cfg.IP {
		if group.Name != "player" || len(group.Gateways) == 0 {
			continue
		}
		g, e := trusted(group.Gateways[0].URL, "https")
		if e != nil {
			return gatewayConfig{}, e
		}
		if checkPackage {
			select {
			case e = <-pkgCheck:
				if e != nil {
					return gatewayConfig{}, e
				}
			case <-ctx.Done():
				return gatewayConfig{}, ctx.Err()
			}
		}
		return gatewayConfig{version: v.Version, url: g.String()}, nil
	}
	return gatewayConfig{}, errors.New("未找到官方网关配置")
}

func warmGatewayConfig(ctx context.Context) {
	_, _ = versionedConfig.get(ctx, publicConfigForLogin)
}
func findRoute(ctx context.Context, live bool) (route, error) {
	var config gatewayConfig
	var e error
	if live {
		config, e = versionedConfig.get(ctx, publicConfigForLogin)
	} else {
		config, e = readGatewayConfig(ctx, false)
	}
	if e != nil {
		return route{}, e
	}
	if !live {
		return fetchRoute(ctx, config)
	}
	return routeWithRecovery(ctx, config, fetchRoute, renewGatewayConfig)
}

// Only explicit endpoint retirement triggers a refresh before login.
// Maintenance, timeouts, rate limits and other failures do not invalidate it.
func routeWithRecovery(ctx context.Context, config gatewayConfig, fetch func(context.Context, gatewayConfig) (route, error), renew func(context.Context) (gatewayConfig, error)) (route, error) {
	r, err := fetch(ctx, config)
	var status *publicHTTPError
	if !errors.As(err, &status) || (status.status != http.StatusNotFound && status.status != http.StatusGone) {
		return r, err
	}
	updated, e := renew(ctx)
	if e != nil {
		return route{}, fmt.Errorf("线路已失效，更新公开配置失败：%w", e)
	}
	if updated == config {
		return route{}, err
	}
	return fetch(ctx, updated)
}

func fetchRoute(ctx context.Context, config gatewayConfig) (route, error) {
	g, e := trusted(config.url, "https")
	if e != nil {
		return route{}, e
	}
	g.Path = "/api/clientgate/routes"
	g.RawPath = ""
	g.RawQuery = url.Values{"platform": {"Web"}, "version": {config.version}, "lang": {"chst"}}.Encode()
	var answer struct {
		Data struct {
			Maintenance []json.RawMessage
			Routes      []route
		}
	}
	if e = publicJSON(ctx, g.String(), &answer); e != nil {
		return route{}, e
	}
	if len(answer.Data.Maintenance) > 0 {
		return route{}, errors.New("雀魂维护中，未登录")
	}
	for _, r := range answer.Data.Routes {
		if r.SSL && r.ID != "" && (r.State == "normal" || r.State == "idle") {
			return r, nil
		}
	}
	return route{}, errors.New("没有可用的官方线路")
}

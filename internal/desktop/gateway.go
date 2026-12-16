package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yueli-games/majsoul-go"
)

type discoveryCache struct {
	mu      sync.Mutex
	value   majsoul.Gateway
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

func readCachedGateway(path string, now time.Time) (majsoul.Gateway, bool) {
	if path == "" {
		return majsoul.Gateway{}, false
	}
	f, e := os.Open(path)
	if e != nil {
		return majsoul.Gateway{}, false
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || len(b) > 4096 {
		return majsoul.Gateway{}, false
	}
	var v storedGateway
	if e = json.Unmarshal(b, &v); e != nil || v.Checked.After(now) || v.Checked.IsZero() {
		return majsoul.Gateway{}, false
	}
	config := majsoul.Gateway{Web: v.Version, URL: v.URL, Package: v.Package}
	if config.Validate() != nil {
		return majsoul.Gateway{}, false
	}
	return config, true
}

func saveCachedGateway(path string, v majsoul.Gateway, now time.Time) {
	if path == "" {
		return
	}
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return
	}
	_ = jsonSave(path, storedGateway{Version: v.Web, URL: v.URL, Package: v.Package, Checked: now})
}

func publicConfigForLogin(ctx context.Context) (majsoul.Gateway, error) {
	file := gatewayCacheFile()
	if v, ok := readCachedGateway(file, time.Now()); ok {
		return v, nil
	}
	return downloadGatewayConfig(ctx)
}

func downloadGatewayConfig(ctx context.Context) (majsoul.Gateway, error) {
	v, e := majsoul.DiscoverGateway(ctx)
	if e == nil {
		saveCachedGateway(gatewayCacheFile(), v, time.Now())
	}
	return v, e
}

var versionedConfig discoveryCache

func renewGatewayConfig(ctx context.Context) (majsoul.Gateway, error) {
	versionedConfig.clear()
	if file := gatewayCacheFile(); file != "" {
		_ = os.Remove(file)
	}
	return versionedConfig.get(ctx, downloadGatewayConfig)
}

func (c *discoveryCache) get(ctx context.Context, load func(context.Context) (majsoul.Gateway, error)) (majsoul.Gateway, error) {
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
				return majsoul.Gateway{}, ctx.Err()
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

func warmGatewayConfig(ctx context.Context) {
	_, _ = versionedConfig.get(ctx, publicConfigForLogin)
}

func withGateway[T any](ctx context.Context, use func(context.Context, majsoul.Gateway) (T, error)) (T, error) {
	cfg, err := versionedConfig.get(ctx, publicConfigForLogin)
	if err != nil {
		var zero T
		return zero, err
	}
	return routeWithRecovery(ctx, cfg, use, renewGatewayConfig)
}

// This error is specific to the public route lookup before the handshake.
// Neither rejected logins nor lost replies can cause a second login.
func routeWithRecovery[T any](ctx context.Context, cfg majsoul.Gateway, use func(context.Context, majsoul.Gateway) (T, error), renew func(context.Context) (majsoul.Gateway, error)) (T, error) {
	v, err := use(ctx, cfg)
	if !errors.Is(err, majsoul.ErrRouteRetired) {
		return v, err
	}
	next, refreshErr := renew(ctx)
	if refreshErr != nil {
		return v, fmt.Errorf("线路已失效，更新公开配置失败：%w", gameError(refreshErr))
	}
	if next == cfg {
		return v, err
	}
	return use(ctx, next)
}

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
	running *configLoad
}

type configLoad struct {
	done chan struct{}
	cfg  majsoul.Gateway
	err  error
}

const configFreshness = 5 * time.Minute

// Only public routing and WebGL metadata. No write approvals or account data.
type storedGateway struct {
	Version, URL, Package, Resource, BundleHash string
	Alternates                                  [2]string
	Checked                                     time.Time
}

func gatewayCacheFile() string {
	root, e := os.UserCacheDir()
	if e != nil {
		return ""
	}
	return filepath.Join(root, "majsoul-assistant", "gateway-v3.json")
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
	config := majsoul.Gateway{Web: v.Version, URL: v.URL, Package: v.Package, Resource: v.Resource, BundleHash: v.BundleHash, Alternates: v.Alternates}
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
	_ = jsonSave(path, storedGateway{Version: v.Web, URL: v.URL, Package: v.Package, Resource: v.Resource, BundleHash: v.BundleHash, Alternates: v.Alternates, Checked: now})
}

type gatewayAccess struct{ *majsoul.Network }

func (n gatewayAccess) publicConfigForLogin(ctx context.Context) (majsoul.Gateway, error) {
	file := gatewayCacheFile()
	if v, ok := readCachedGateway(file, time.Now()); ok {
		next, err := n.RefreshGateway(ctx, &v)
		if err == nil && next != v {
			saveCachedGateway(file, next, time.Now())
		}
		return next, err
	}
	return n.download(ctx)
}

func (n gatewayAccess) download(ctx context.Context) (majsoul.Gateway, error) {
	v, e := n.RefreshGateway(ctx, nil)
	if e == nil {
		saveCachedGateway(gatewayCacheFile(), v, time.Now())
	}
	return v, e
}

var versionedConfig discoveryCache

// Save the configuration actually used by a login if the SDK discovered a
// rollout after the desktop cache had already been populated.
func (c *discoveryCache) replace(old, next majsoul.Gateway) {
	if old == next {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.value != old || c.running != nil {
		return
	}
	c.value = next
	c.expires = time.Now().Add(configFreshness)
	saveCachedGateway(gatewayCacheFile(), next, time.Now())
}

func (n gatewayAccess) renew(ctx context.Context) (majsoul.Gateway, error) {
	versionedConfig.clear()
	if file := gatewayCacheFile(); file != "" {
		_ = os.Remove(file)
	}
	return versionedConfig.get(ctx, n.download)
}

func (c *discoveryCache) get(ctx context.Context, load func(context.Context) (majsoul.Gateway, error)) (majsoul.Gateway, error) {
	c.mu.Lock()
	if time.Now().Before(c.expires) {
		v := c.value
		c.mu.Unlock()
		return v, nil
	}
	if pending := c.running; pending != nil {
		c.mu.Unlock()
		select {
		case <-pending.done:
			// A failed warm-up (including throttling) is shared only with
			// callers already waiting for it. A new click can try again.
			return pending.cfg, pending.err
		case <-ctx.Done():
			return majsoul.Gateway{}, ctx.Err()
		}
	}
	job := &configLoad{done: make(chan struct{})}
	c.running = job
	c.mu.Unlock()

	job.cfg, job.err = load(ctx)
	c.mu.Lock()
	if c.running == job {
		if job.err == nil {
			c.value = job.cfg
			c.expires = time.Now().Add(configFreshness)
		}
		c.running = nil
	}
	close(job.done)
	c.mu.Unlock()
	return job.cfg, job.err
}

func (c *discoveryCache) clear() {
	c.mu.Lock()
	c.expires = time.Time{}
	c.running = nil
	c.mu.Unlock()
}

func (m Manager) warmGatewayConfig(ctx context.Context) {
	n, err := m.gameNetwork(ctx)
	if err != nil {
		return
	}
	defer n.CloseIdleConnections()
	_, _ = versionedConfig.get(ctx, n.publicConfigForLogin)
}

func withGateway[T any](ctx context.Context, n gatewayAccess, use func(context.Context, majsoul.Gateway) (T, error)) (T, error) {
	cfg, err := versionedConfig.get(ctx, n.publicConfigForLogin)
	if err != nil {
		var zero T
		return zero, err
	}
	return routeWithRecovery(ctx, cfg, use, n.renew)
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
		return v, fmt.Errorf("线路已失效，更新公开配置失败：%w", refreshErr)
	}
	if next == cfg {
		return v, err
	}
	return use(ctx, next)
}

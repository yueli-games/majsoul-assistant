package desktop

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/yueli-games/majsoul-go"
)

const diagnosisTimeout = 35 * time.Second

var networkModes = map[networkMode]string{systemMode: "跟随系统", directMode: "直连", customMode: "自定义"}

type networkStep struct {
	Stage   majsoul.NetworkStage
	Problem majsoul.NetworkProblem
	Status  int
	MS      int64
}

type networkReport struct {
	App, SDK, Go           string
	Platform, OS, Arch     string
	Cores                  int
	Package, Web, Resource string
	Mode, Path, Cache      string
	DNS, TCP, TLS          string
	MS                     int64
	Steps                  []networkStep
}

func newNetworkReport(mode networkMode) networkReport {
	sdk := "本地"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/yueli-games/majsoul-go" && dep.Replace == nil && sdkPattern.MatchString(dep.Version) {
				sdk = dep.Version
			}
		}
	}
	platform := map[string]string{"darwin": "macOS", "windows": "Windows", "linux": "Linux"}[runtime.GOOS]
	osVersion := systemVersion()
	if !osPattern.MatchString(osVersion) {
		osVersion = "-"
	}
	goVersion := runtime.Version()
	if !goPattern.MatchString(goVersion) {
		goVersion = "-"
	}
	return networkReport{App: currentBuild(), SDK: sdk, Go: goVersion, Platform: platform, OS: osVersion, Arch: runtime.GOARCH, Cores: runtime.NumCPU(),
		Package: "-", Web: "-", Resource: "-", Mode: networkModes[mode], Path: "未连接", Cache: "未核对", DNS: "未观测", TCP: "未观测", TLS: "未观测"}
}

func (r networkReport) last() networkStep {
	if len(r.Steps) == 0 {
		return networkStep{}
	}
	return r.Steps[len(r.Steps)-1]
}

func (r networkReport) passed() bool {
	return r.last().Stage == majsoul.StageHandshake && r.last().Problem == ""
}

func (r networkReport) switched() bool {
	if !r.passed() {
		return false
	}
	for _, step := range r.Steps {
		switch step.Stage {
		case majsoul.StageRoutes, majsoul.StageWebSocket, majsoul.StageHandshake:
			if step.Problem != "" {
				return true
			}
		}
	}
	return false
}

// Only outcomes are retained. Trace callbacks may outlive an HTTP request,
// so take a snapshot instead of returning the live collector to the UI.
type probeTrace struct {
	mu     sync.Mutex
	report networkReport
}

func (t *probeTrace) observe(e majsoul.NetworkEvent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e.Version != "" {
		switch e.Stage {
		case majsoul.StagePackage:
			t.report.Package = e.Version
		case majsoul.StageWeb:
			t.report.Web = e.Version
		case majsoul.StageResources:
			t.report.Resource = e.Version
		}
	}
	// A bundle rollout is fenced by multiple fingerprint reads. Group their
	// timings, but keep every failed check and each route attempt separate.
	if e.Stage == majsoul.StageFingerprint && e.Problem == "" {
		for i, s := range t.report.Steps {
			if s.Stage == e.Stage && s.Problem == "" {
				t.report.Steps[i].MS += e.Duration.Milliseconds()
				return
			}
		}
	}
	t.report.Steps = append(t.report.Steps, networkStep{e.Stage, e.Problem, e.HTTPStatus, e.Duration.Milliseconds()})
}

func (t *probeTrace) path(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.report.Path == "未连接" {
		t.report.Path = s
	} else if t.report.Path != s {
		t.report.Path = "混合"
	}
}

func (t *probeTrace) trace() *httptrace.ClientTrace {
	note := func(field *string, err error) {
		// A parallel dial canceled because another address connected is
		// not a failed TCP connection.
		if errors.Is(err, context.Canceled) {
			return
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		value := "通过"
		if err != nil {
			value = "失败"
		}
		if *field == "未观测" {
			*field = value
		} else if *field != value {
			*field = "部分失败"
		}
	}
	return &httptrace.ClientTrace{
		DNSDone:          func(v httptrace.DNSDoneInfo) { note(&t.report.DNS, v.Err) },
		ConnectDone:      func(_, _ string, err error) { note(&t.report.TCP, err) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) { note(&t.report.TLS, err) },
	}
}

func (t *probeTrace) selector(proxy proxySelector) proxySelector {
	if proxy == nil {
		t.path("直连")
		return nil
	}
	return func(req *http.Request) (*url.URL, error) {
		u, err := proxy(req)
		switch {
		case err != nil:
			t.path("未连接")
		case u == nil:
			t.path("直连")
		case u.Scheme == "socks5":
			t.path("SOCKS5")
		default:
			t.path("HTTP")
		}
		return u, err
	}
}

func (t *probeTrace) finish(start time.Time, err error) networkReport {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.report
	r.MS = time.Since(start).Milliseconds()
	// Parallel branches canceled by a failed request are not additional failures.
	r.Steps = nil
	for _, s := range t.report.Steps {
		if s.Problem != majsoul.ProblemCanceled {
			r.Steps = append(r.Steps, s)
		}
	}
	if err != nil {
		step := networkStep{Stage: stageProxy, Problem: majsoul.ProblemProxy}
		var e *majsoul.NetworkError
		switch {
		case errors.As(err, &e):
			step.Stage, step.Problem, step.Status = e.Stage, e.Problem, e.HTTPStatus
		case errors.Is(err, errAutoProxy):
			step.Problem = problemAuto
		case errors.Is(err, context.Canceled):
			step.Problem = majsoul.ProblemCanceled
		case errors.Is(err, context.DeadlineExceeded):
			step.Problem = majsoul.ProblemTimeout
		}
		// Put the root cause last even if a concurrent success arrived later.
		for i := len(r.Steps) - 1; i >= 0; i-- {
			s := r.Steps[i]
			if s.Stage == step.Stage && s.Problem == step.Problem && s.Status == step.Status {
				step = s
				r.Steps = append(r.Steps[:i], r.Steps[i+1:]...)
				break
			}
		}
		r.Steps = append(r.Steps, step)
	}
	return r
}

// A probe has no Manager, account lock or login callback. It uses the form's
// selected proxy, never the application's updater channel or a parked socket.
func diagnose(parent context.Context, p networkPreferences) networkReport {
	start := time.Now()
	t := &probeTrace{report: newNetworkReport(p.Mode)}
	ctx, cancel := context.WithTimeout(parent, diagnosisTimeout)
	defer cancel()
	proxy, err := p.proxy(ctx)
	if err != nil {
		return t.finish(start, err)
	}
	ctx = httptrace.WithClientTrace(ctx, t.trace())
	n := majsoul.NewNetwork(majsoul.NetworkOptions{Proxy: t.selector(proxy), Observe: t.observe})
	defer n.CloseIdleConnections()
	file := gatewayCacheFile()
	prev, ok := readCachedGateway(file, time.Now())
	var cached *majsoul.Gateway
	if ok {
		cached = &prev
	}
	cfg, err := n.RefreshGateway(ctx, cached)
	if err == nil {
		t.mu.Lock()
		t.report.Package, t.report.Resource, t.report.Web = cfg.Package, cfg.Resource, cfg.Web
		t.report.Cache = "未命中"
		if ok && prev == cfg {
			t.report.Cache = "命中"
		} else if ok {
			t.report.Cache = "更新"
		}
		t.mu.Unlock()
		next, e := routeWithRecovery(ctx, cfg, func(ctx context.Context, v majsoul.Gateway) (majsoul.Gateway, error) {
			return n.Probe(ctx, &v)
		}, func(ctx context.Context) (majsoul.Gateway, error) { return n.RefreshGateway(ctx, nil) })
		err = e
		if err == nil {
			t.mu.Lock()
			t.report.Package, t.report.Resource, t.report.Web = next.Package, next.Resource, next.Web
			if cfg != next {
				t.report.Cache = "更新"
			}
			t.mu.Unlock()
			if next != prev {
				versionedConfig.clear()
				saveCachedGateway(file, next, time.Now())
			}
		}
	}
	return t.finish(start, err)
}

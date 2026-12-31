package desktop

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yueli-games/majsoul-go"
)

func TestNetworkPreferenceIsolation(t *testing.T) {
	m := Manager{t.TempDir()}
	base, err := m.networkSettings()
	if err != nil || base.Mode != systemMode {
		t.Fatal("unset mode", err)
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7890")
	t.Setenv("NO_PROXY", "router.maj-soul.com")
	check := func(p networkPreferences, host, expected string) {
		t.Helper()
		sel, e := p.proxy(t.Context())
		if e != nil {
			t.Fatal(e)
		}
		got := ""
		if sel != nil {
			proxy, e := sel(&http.Request{URL: &url.URL{Scheme: "https", Host: host}})
			if e != nil {
				t.Fatal(e)
			}
			if proxy != nil {
				got = proxy.String()
			}
		}
		if got != expected {
			t.Error("wrong connection path for", p.Mode)
		}
	}
	check(base, "game.maj-soul.com", "http://127.0.0.1:7890")
	check(base, "router.maj-soul.com", "")
	check(networkPreferences{Mode: directMode}, "game.maj-soul.com", "")
	custom := networkPreferences{Mode: customMode, Address: "socks5://[::1]:1080"}
	check(custom, "router.maj-soul.com", custom.Address)
	saved, err := m.saveNetwork(base, custom)
	if err != nil || saved != custom {
		t.Fatal(err)
	}
	if p, e := m.networkSettings(); e != nil || p != custom {
		t.Fatal("did not persist")
	}
	if _, err = m.saveNetwork(base, networkPreferences{Mode: directMode}); !errors.Is(err, errNetworkConflict) {
		t.Fatal("stale edit accepted")
	}
	release, e := m.acquire()
	if e != nil {
		t.Fatal(e)
	}
	_, err = m.saveNetwork(custom, base)
	release()
	if !errors.Is(err, errLockBusy) {
		t.Fatal("overrode active task")
	}
	for _, bad := range []string{"", "localhost", "127.0.0.1:0", "http://:1080", "socks5://localhost:99999", "127.0.0.1:7890/x", "https://server:87", "http://server:80?q=x", "http://server:87#", "http://name:private-fixture@server:8000", "file:///tmp/file", "bad value:1234", "a\nb:1080"} {
		if _, e := m.saveNetwork(custom, networkPreferences{Mode: customMode, Address: bad}); !errors.Is(e, errProxyAddress) || strings.Contains(e.Error(), "private-fixture") {
			t.Fatal("unsafe input accepted or disclosed")
		}
	}
	if _, err = m.saveNetwork(custom, networkPreferences{Mode: directMode}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(m.Dir, "desktop-network.json"))
	if strings.Contains(string(b), "1080") {
		t.Fatal("unused proxy retained")
	}
	for _, name := range []string{"desktop-login", "desktop-settings.json", "desktop-day.json", "desktop-log.json", "desktop-updates.json"} {
		if _, err = os.Stat(filepath.Join(m.Dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("touched unrelated settings", name)
		}
	}
}

func fixtureReport() networkReport {
	r := newNetworkReport(directMode)
	r.MS = 2455
	r.Path = "直连"
	r.Cache = "命中"
	r.Package, r.Web, r.Resource = "4.0.52", "0.11.252.w", "0.16.307"
	r.DNS, r.TCP, r.TLS = "通过", "部分失败", "通过"
	r.Steps = []networkStep{{Stage: majsoul.StagePackage, MS: 135}, {Stage: majsoul.StageWeb, MS: 156}, {Stage: majsoul.StageRoutes, MS: 420},
		{Stage: majsoul.StageWebSocket, Problem: majsoul.ProblemHTTP, Status: 503, MS: 285}, {Stage: majsoul.StageWebSocket, MS: 982}, {Stage: majsoul.StageHandshake, MS: 145}}
	return r
}

func TestPasteReportOnlyAcceptsKnownFields(t *testing.T) {
	r := fixtureReport()
	r.App, r.SDK = "v0.4.1", "v0.0.0-20261229091603-023986907b54"
	text := r.text()
	got, e := parseReport(strings.ReplaceAll(text, "\n", "\r\n"))
	if e != nil || got.text() != text || !got.passed() {
		t.Fatal(e, text)
	}
	for _, bad := range []string{"", text + "\nIP 192.168.1.1", strings.Replace(text, "arm64", "private-fixture", 1) + "...", strings.Replace(text, "设备", "账号", 1), text[:len(text)-3], strings.Repeat("a", 4097), strings.Replace(text, "命中", "http://user:private-fixture@host", 1)} {
		if record, e := parseReport(bad); e == nil || record != nil || strings.Contains(e.Error(), "private-fixture") {
			t.Fatal("unexpected paste accepted")
		}
	}
	for problem := range problemNames {
		if problem == "" {
			continue
		}
		r.Steps = []networkStep{{Stage: majsoul.StageWebSocket, Problem: problem, MS: 25}}
		if problem == majsoul.ProblemHTTP {
			r.Steps[0].Status = 429
		}
		got, e = parseReport(r.text())
		if e != nil || got.passed() || got.last() != r.last() {
			t.Fatal("failed report changed", problem, e)
		}
	}
}

func TestDiagnosticControlsAndClipboard(t *testing.T) {
	m := Manager{t.TempDir()}
	var d *desk
	x := ui.NewTester(func() { d = deskView(m, true) }, 530, 500)
	defer x.Close()
	click := func(label string) {
		t.Helper()
		if e := x.Click(label); e != nil {
			t.Fatalf("%s: %v %v", label, e, x.Texts())
		}
	}
	wait := func() {
		t.Helper()
		for until := time.Now().Add(2 * time.Second); d.network.running.Peek() && time.Now().Before(until); {
			time.Sleep(time.Millisecond)
			x.Frame()
		}
		if d.network.running.Peek() {
			t.Fatal("probe did not finish")
		}
	}
	checked := make(chan networkPreferences, 2)
	d.network.check = func(_ context.Context, p networkPreferences) networkReport {
		checked <- p
		return fixtureReport()
	}
	click("网络检测")
	click("直连")
	click("开始检测")
	wait()
	click("复制报告")
	if p := <-checked; p.Mode != directMode {
		t.Fatal("ignored selection")
	}
	if x.Clipboard() != fixtureReport().text() {
		t.Fatal("clipboard", x.Texts())
	}
	click("自定义代理")
	click("粘贴报告")
	if !d.network.pasted.Peek() || d.network.report.Peek() == nil || len(checked) != 0 {
		t.Fatal("paste must stay local", x.Texts())
	}
	if p, _ := m.networkSettings(); p.Mode != systemMode {
		t.Fatal("test changed saved mode")
	}
	x.SetClipboard("http://name:private-fixture@localhost:7890")
	click("粘贴地址")
	if d.network.address.Peek() != "" || x.HasText("private-fixture") {
		t.Fatal("exposed credentials")
	}
	x.SetClipboard("127.0.0.1:7890")
	click("粘贴地址")
	click("保存方式")
	if p, e := m.networkSettings(); e != nil || p.Address != "http://127.0.0.1:7890" || p.Mode != customMode {
		t.Fatal("failed to save", e, x.Texts())
	}
	d.network.check = func(ctx context.Context, _ networkPreferences) networkReport { <-ctx.Done(); return fixtureReport() }
	click("开始检测")
	click("取消检测")
	wait()
	if d.network.report.Peek() != nil {
		t.Fatal("published canceled result")
	}
	click("关闭网络检测")
	click("设置")
	click("网络检测")
	if d.network.value().Mode != customMode {
		t.Fatal("did not reload choice")
	}
	click("开始检测")
	click("关闭网络检测")
	wait()
	if d.network.open.Peek() || d.network.report.Peek() != nil {
		t.Fatal("detached worker updated the dialog")
	}
}

func TestProbeErrorDoesNotIncludeUnderlyingText(t *testing.T) {
	safe := gameError(&majsoul.NetworkError{Stage: majsoul.StageRoutes, Problem: majsoul.ProblemHTTP, HTTPStatus: 429})
	if !strings.Contains(safe.Error(), "429") {
		t.Fatal("HTTP status lost")
	}
	trace := &probeTrace{report: newNetworkReport(systemMode)}
	trace.observe(majsoul.NetworkEvent{Stage: majsoul.StageRoutes, Problem: majsoul.ProblemDNS})
	trace.observe(majsoul.NetworkEvent{Stage: majsoul.StagePackage, Problem: majsoul.ProblemCanceled})
	r := trace.finish(time.Now(), &majsoul.NetworkError{Stage: majsoul.StageRoutes, Problem: majsoul.ProblemDNS})
	if r.last().Problem != majsoul.ProblemDNS || len(r.Steps) != 1 {
		t.Fatal("concurrent cancellation hid root cause")
	}
}

// This context signals when a caller begins waiting for a warm-up.
type waitingForConfig struct {
	context.Context
	waiting chan struct{}
}

func (w waitingForConfig) Done() <-chan struct{} {
	select {
	case w.waiting <- struct{}{}:
	default:
	}
	return w.Context.Done()
}

func TestWarmupSharesFailuresAndRespectsNetworkChange(t *testing.T) {
	var cache discoveryCache
	for _, invalidate := range []bool{false, true} {
		cache.clear()
		started, finish := make(chan struct{}), make(chan struct{})
		done := make(chan error, 2)
		go func() {
			_, err := cache.get(t.Context(), func(context.Context) (majsoul.Gateway, error) {
				close(started)
				<-finish
				if invalidate {
					return majsoul.Gateway{Web: "1.0.0.w"}, nil
				}
				return majsoul.Gateway{}, majsoul.ErrGateway
			})
			done <- err
		}()
		<-started
		ctx := waitingForConfig{t.Context(), make(chan struct{}, 1)}
		go func() {
			_, err := cache.get(ctx, func(context.Context) (majsoul.Gateway, error) {
				return majsoul.Gateway{}, errors.New("duplicate request")
			})
			done <- err
		}()
		select {
		case <-ctx.waiting:
		case <-time.After(2 * time.Second):
			close(finish)
			t.Fatal("warm-up not shared")
		}
		next := majsoul.Gateway{Web: "1.0.1.w"}
		fresh := func(context.Context) (majsoul.Gateway, error) { return next, nil }
		if invalidate {
			cache.clear()
			if got, e := cache.get(t.Context(), fresh); e != nil || got != next {
				t.Fatal("stale after clear")
			}
		}
		close(finish)
		for range 2 {
			e := <-done
			if invalidate && e != nil || !invalidate && !errors.Is(e, majsoul.ErrGateway) {
				t.Fatal("wrong shared result", e)
			}
		}
		if got, e := cache.get(t.Context(), fresh); e != nil || got != next {
			t.Fatal("cached failure or stale result")
		}
	}
}

func TestBrokenNetworkPreferenceRequiresExplicitChoice(t *testing.T) {
	m := Manager{t.TempDir()}
	if err := os.WriteFile(filepath.Join(m.Dir, "desktop-network.json"), []byte(`{"mode":"custom","address":"http://name:private-fixture@bad:7890"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.gameNetwork(t.Context()); !errors.Is(err, errNetworkSettings) {
		t.Fatal("invalid saved mode initiated a connection")
	}
	var d *desk
	x := ui.NewTester(func() { d = deskView(m, true) }, 530, 500)
	defer x.Close()
	if err := x.Click("网络检测"); err != nil {
		t.Fatal(err)
	}
	if d.network.value().Mode != "" || x.HasText("private-fixture") {
		t.Fatal("corrupt setting changed routes or exposed input")
	}
	if e := x.Click("直连"); e != nil {
		t.Fatal(e)
	}
	if e := x.Click("保存方式"); e != nil {
		t.Fatal(e)
	}
	if p, e := m.networkSettings(); e != nil || p.Mode != directMode {
		t.Fatal("could not repair explicitly", e)
	}
}

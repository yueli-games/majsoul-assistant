package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yueli-games/majsoul-assistant/internal/appupdate"
)

func TestUpdateCheckReservation(t *testing.T) {
	m := Manager{t.TempDir()}
	now := time.Now()
	p, ok, e := m.beginUpdateCheck(true, now)
	if e != nil || !ok || p.Channel != appupdate.GitHub {
		t.Fatal(p, ok, e)
	}
	if _, ok, e := m.beginUpdateCheck(true, now.Add(23*time.Hour)); e != nil || ok {
		t.Fatal("repeated automatic check", ok, e)
	}
	if _, ok, e := m.beginUpdateCheck(true, now.Add(updateInterval)); e != nil || !ok {
		t.Fatal("next day", ok, e)
	}
	if _, e = m.editUpdates(func(p *updatePreferences) bool { p.Channel = appupdate.Proxy; p.ManualOnly = true; return true }); e != nil {
		t.Fatal(e)
	}
	if _, ok, e := m.beginUpdateCheck(true, now.Add(48*time.Hour)); e != nil || ok {
		t.Fatal("manual setting ignored", ok, e)
	}
	if p, ok, e := m.beginUpdateCheck(false, now.Add(48*time.Hour)); e != nil || !ok || p.Channel != appupdate.Proxy {
		t.Fatal("manual check", p, ok, e)
	}
	if e = os.WriteFile(filepath.Join(m.Dir, "desktop-updates.json"), []byte(`{"channel":"https://not-a-channel.invalid"}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, ok, e := m.beginUpdateCheck(false, now); ok || !errors.Is(e, errUpdateSettings) {
		t.Fatal("invalid channel accepted", ok, e)
	}
	for _, name := range []string{"desktop-settings.json", "desktop-day.json", "desktop-login", "desktop-log.json"} {
		if _, e = os.Stat(filepath.Join(m.Dir, name)); !errors.Is(e, os.ErrNotExist) {
			t.Fatalf("touched %s", name)
		}
	}
}

func TestApplyWaitsForAccountAndRechecksIdentity(t *testing.T) {
	m := Manager{t.TempDir()}
	running := runningApplication()
	release, err := m.acquire()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	if _, e := m.enterUpdate(ctx, running, appupdate.GitHub, cancel); !errors.Is(e, context.Canceled) {
		t.Fatal("cancellation did not stop installation", e)
	}
	if _, e := m.acquire(); !errors.Is(e, errLockBusy) {
		t.Fatal("account lock was broken", e)
	}
	done, e := m.enterUpdate(t.Context(), running, appupdate.GitHub, release)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := m.acquire(); !errors.Is(e, errLockBusy) {
		t.Fatal("installation did not exclude rewards", e)
	}
	done()
	if _, e := m.enterUpdate(t.Context(), updateTarget{}, appupdate.GitHub, nil); !errors.Is(e, errUpdateReplaced) {
		t.Fatal("different executable", e)
	}
	if _, e := m.enterUpdate(t.Context(), running, appupdate.Proxy, nil); !errors.Is(e, errUpdateChanged) {
		t.Fatal("different channel", e)
	}
	if free, e := m.acquire(); e != nil {
		t.Fatal(e)
	} else {
		free()
	}
}

func TestUpdateChannelAndSkip(t *testing.T) {
	m := Manager{t.TempDir()}
	var d *desk
	calls := make(chan appupdate.Channel, 4)
	x := ui.NewTester(func() {
		d = deskView(m, true)
		d.updates.check = func(ctx context.Context, c appupdate.Channel) (*appupdate.Offer, error) {
			calls <- c
			return &appupdate.Offer{Channel: c, Version: "1.2.3", Notes: "测试更新", Bytes: 2048}, nil
		}
	}, 530, 500)
	defer x.Close()
	click := func(s string) {
		t.Helper()
		if err := x.Click(s); err != nil {
			t.Fatalf("%s: %v, %v", s, err, x.Texts())
		}
	}
	await := func() {
		t.Helper()
		end := time.Now().Add(3 * time.Second)
		for d.updates.phase.Peek() == updateChecking && time.Now().Before(end) {
			time.Sleep(3 * time.Millisecond)
			x.Frame()
		}
		if d.updates.phase.Peek() == updateChecking {
			t.Fatal("check did not finish")
		}
	}
	x.Advance(12 * time.Second)
	click("设置")
	click("软件更新")
	click("ghproxy")
	click("每天自动检查一次")
	if len(calls) != 0 {
		t.Fatal("network started without checking")
	}
	click("检查更新")
	await()
	if len(calls) != 1 || <-calls != appupdate.Proxy || d.updates.offer.Peek() == nil {
		t.Fatal("wrong first route", x.Texts())
	}
	click("跳过此版")
	p, e := m.updateSettings()
	if e != nil || p.Channel != appupdate.Proxy || !p.ManualOnly || p.Skipped != "1.2.3" {
		t.Fatal(p, e)
	}
	click("软件更新")
	click("检查更新")
	await()
	if len(calls) != 1 || <-calls != appupdate.Proxy || d.updates.offer.Peek() == nil {
		t.Fatal("manual check hid skipped version")
	}
	click("GitHub 直连")
	if d.updates.offer.Peek() != nil {
		t.Fatal("retained offer after channel change")
	}
	click("检查更新")
	await()
	if len(calls) != 1 || <-calls != appupdate.GitHub {
		t.Fatal("wrong second route")
	}
	click("稍后")
	if d.updates.open.Peek() || d.updates.offer.Peek() == nil {
		t.Fatal("later did not preserve availability")
	}
}

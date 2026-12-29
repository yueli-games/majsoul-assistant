package desktop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestConcurrentSettingsEdits(t *testing.T) {
	m := Manager{t.TempDir()}
	base := Settings{Mode: "fixed", Start: "10:00", End: "11:00", AutoBuyGifts: true, MonthTicket: true, CatchUp: true, Enabled: true}
	if err := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), base); err != nil {
		t.Fatal(err)
	}
	edit, disabled := base, base
	edit.Start = "09:30"
	disabled.AutoBuyGifts, disabled.MonthTicket = false, false
	if _, err := m.save(base, disabled); err != nil {
		t.Fatal(err)
	}
	merged, err := m.save(base, edit)
	if err != nil || merged.AutoBuyGifts || merged.MonthTicket || !merged.Enabled || merged.Start != "09:30" {
		t.Fatal("old form restored disabled options", err)
	}
	edit.Start = "12:00"
	edit.AutoBuyGifts = false
	got, err := m.save(base, edit)
	latest, e := m.settings()
	if !errors.Is(err, errSettingsConflict) || e != nil || latest != merged || got != latest {
		t.Fatal("conflicting time silently overwritten", err, e)
	}
}

func TestWindowSavesOnlyItsOwnChanges(t *testing.T) {
	m := Manager{t.TempDir()}
	initial, _ := m.settings()
	both := initial
	both.MonthTicket, both.AutoBuyGifts = true, true
	base, err := m.save(initial, both)
	if err != nil {
		t.Fatal(err)
	}
	x := ui.NewTester(func() { deskView(m, true) }, 620, 610)
	defer x.Close()
	click := func(name string) {
		t.Helper()
		if e := x.Click(name); e != nil {
			t.Fatal(e)
		}
	}
	click("设置")
	click("错过后当天补领")
	if _, err = m.save(base, initial); err != nil {
		t.Fatal(err)
	}
	click("保存设置")
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end) && !x.HasExactText("已保存"); {
		time.Sleep(5 * time.Millisecond)
		x.Frame()
	}
	got, err := m.settings()
	if err != nil || got.CatchUp || got.AutoBuyGifts || got.MonthTicket || !x.HasExactText("已保存") {
		t.Fatal("first window overwrote purchase choices", err)
	}
	// Turn the verified off switch back on. A stale form would invert it.
	click("自动购买礼物")
	click("保存设置")
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
		x.Frame()
		got, err = m.settings()
		if err == nil && got.AutoBuyGifts && !got.MonthTicket && x.HasExactText("已保存") {
			return
		}
	}
	t.Fatal("window did not adopt the actual saved switches", err)
}

func TestOSLockOwnerExit(t *testing.T) {
	const key = "MAJSOUL_LOCK_TEST_DIR"
	if dir := os.Getenv(key); dir != "" {
		m := Manager{dir}
		account, err := m.acquire()
		if err != nil {
			t.Fatal(err)
		}
		defer account()
		config, err := m.scheduleLock()
		if err != nil {
			t.Fatal(err)
		}
		defer config()
		// Exercise abrupt process termination: defers never run.
		os.Exit(23)
	}
	m := Manager{t.TempDir()}
	s := Settings{Mode: "fixed", Start: "00:00", CatchUp: true, Enabled: true}
	if err := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), s); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestOSLockOwnerExit$")
	cmd.Env = append(os.Environ(), key+"="+m.Dir)
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 23 {
		t.Fatal("failed to reproduce owner exit", err)
	}
	unlock, err := m.acquire()
	if err != nil {
		t.Fatal("dead account lock", err)
	}
	if _, err = m.run("tick"); !errors.Is(err, errLockBusy) {
		t.Fatal("overlapping tick did not detect active owner", err)
	}
	history, err := m.history()
	if err != nil || len(history) != 1 || history[0].OK {
		t.Fatal("lock failure not recorded", err)
	}
	unlock()
	if _, err := m.pause(func() error { return nil }); err != nil {
		t.Fatal("dead schedule lock", err)
	}
	settings, err := m.settings()
	if err != nil || settings.Enabled || settings.CleanupPending {
		t.Fatal("could not pause after owner exit", err)
	}
	if text, err := m.run("tick"); err != nil || text != "" {
		t.Fatal("disabled tick ran", err)
	}
}

func TestLockStorageFailureIsNotContention(t *testing.T) {
	m := Manager{t.TempDir()}
	if err := os.Mkdir(filepath.Join(m.Dir, "claim.lck"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.acquire(); !errors.Is(err, errLockStore) || errors.Is(err, errLockBusy) {
		t.Fatal(err)
	}
}

func TestAccountSwitchRejectsUnwritableSummary(t *testing.T) {
	m := Manager{t.TempDir()}
	older := testAccount(100).view(time.Now())
	newer := testAccount(200).view(time.Now())
	identity, err := m.storeLogin([]byte("fixture-a"), older)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.Dir, "desktop-account-view.json")
	if err := os.Rename(path, path+".original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = m.storeLogin([]byte("fixture-b"), newer); !errors.Is(err, errViewSave) {
		t.Fatal("save failure ignored", err)
	}
	saved, err := os.Stat(filepath.Join(m.Dir, "desktop-login"))
	if err != nil || !sameLogin(identity, saved) || !m.accountView().Updated.IsZero() {
		t.Fatal("broken summary changed account", err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path+".original", path); err != nil {
		t.Fatal(err)
	}
	changed, err := m.storeLogin([]byte("fixture-b"), newer)
	if err != nil || sameLogin(identity, changed) || m.accountView().Balance != newer.Balance {
		t.Fatal("could not recover a valid pair", err)
	}
}

func TestStorageErrorPreservesTransactionError(t *testing.T) {
	m := Manager{t.TempDir()}
	if err := os.Mkdir(filepath.Join(m.Dir, "desktop-log.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := m.recordRun("", "", errReviveRefused); !errors.Is(err, errReviveRefused) || !errors.Is(err, errHistorySave) {
		t.Fatal("lost remote or local error", err)
	}
	if last := lastRun(m); last.Text == "" || last.OK {
		t.Fatal("history failure hidden")
	}
}

func TestPauseWhileOrderIsReserved(t *testing.T) {
	m := Manager{t.TempDir()}
	s := Settings{Enabled: true, Mode: "fixed", Start: "10:00", AutoBuyGifts: true}
	if err := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), s); err != nil {
		t.Fatal(err)
	}
	unlock, err := m.acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	c := newPathSession(t, 44000)
	budget, err := m.giftBudget(42, ticketTime(162000))
	if err != nil {
		t.Fatal(err)
	}
	checked := false
	plan := m.rewards(s, func() error {
		usage, e := readJSON(budget.path, giftUsage{})
		if e != nil || usage.Pending != greenPrice {
			t.Fatal("switch must be checked after reservation", e)
		}
		checked = true
		if _, err := m.pause(func() error { t.Fatal("cannot unregister during active run"); return nil }); err != nil {
			t.Fatal(err)
		}
		return m.stillActive()
	}, m.cacheAccount)
	_, err = plan.run(t.Context(), c, c.initial)
	after, e := m.giftBudget(42, ticketTime(162000))
	if !checked || err == nil || len(c.writes) != 0 || e != nil || after.Pending != 0 || after.Spent != 0 {
		t.Fatal("paused run spent or stranded an allowance", err, e)
	}
}

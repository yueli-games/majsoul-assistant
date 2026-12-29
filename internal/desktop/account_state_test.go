package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPauseDisablesBeforeUnregisterAndDoesNotInterruptActiveJob(t *testing.T) {
	m := Manager{t.TempDir()}
	p := filepath.Join(m.Dir, "desktop-settings.json")
	if e := jsonSave(p, Settings{Mode: "fixed", Start: "02:00", Enabled: true}); e != nil {
		t.Fatal(e)
	}
	release, e := m.acquire()
	if e != nil {
		t.Fatal(e)
	}
	calls := 0
	if msg, e := m.pause(func() error { calls++; return nil }); e != nil || !strings.Contains(msg, "已停用") {
		t.Fatal(msg, e)
	}
	s, e := m.settings()
	if e != nil || s.Enabled || !s.CleanupPending || calls != 0 {
		t.Fatal(s, e, calls)
	}
	if e = m.stillActive(); e == nil {
		t.Fatal("paused job can send writes")
	}
	release()
	if _, e = m.pause(func() error {
		calls++
		inside, e := m.settings()
		if e != nil || inside.Enabled {
			t.Fatal("config was not disabled first")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	s, _ = m.settings()
	if s.Enabled || s.CleanupPending || calls != 1 {
		t.Fatal(s, calls)
	}
}
func TestPauseReportsCleanupFailureWithoutReenabling(t *testing.T) {
	m := Manager{t.TempDir()}
	if e := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), Settings{Mode: "fixed", Start: "02:00", Enabled: true}); e != nil {
		t.Fatal(e)
	}
	msg, e := m.pause(func() error { return errors.New("mock error") })
	s, _ := m.settings()
	if e != nil || s.Enabled || !s.CleanupPending || !strings.Contains(msg, "未移除") {
		t.Fatal(msg, e, s)
	}
}
func TestAccountCardAndStopButton(t *testing.T) {
	m := Manager{t.TempDir()}
	account := testAccount(25791)
	account.Nickname, account.Claimed = "样例昵称", true
	account.AvatarID = 400101
	if err := m.cacheAccount(account); err != nil {
		t.Fatal(err)
	}
	if e := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), Settings{Mode: "fixed", Start: "02:00", Enabled: true}); e != nil {
		t.Fatal(e)
	}
	x := ui.NewTester(func() { deskView(m, true) }, 600, 610)
	defer x.Close()
	if !x.HasText("样例昵称") || !x.HasText("25,791") || !x.HasText(m.planText()) {
		t.Fatal(x.Texts())
	}
	if _, ok := x.Find("停用定时"); !ok {
		t.Fatal("active schedule cannot be paused", x.Texts())
	}
	if _, ok := x.Find("立即执行"); !ok {
		t.Fatal("missing manual execution")
	}
	if e := x.Click("下次执行"); e != nil {
		t.Fatal(e)
	}
	if x.HasText("停用定时") || x.HasText("样例昵称") {
		t.Fatal("home status leaked into settings", x.Texts())
	}
	if s := claimLabel(AccountView{Claimed: true, Updated: time.Now().AddDate(0, 0, -1)}, time.Now()); s != "待刷新" {
		t.Fatal(s)
	}
}

func TestManualRunRequiresUnchangedAccountAndSettings(t *testing.T) {
	m := Manager{t.TempDir()}
	login := filepath.Join(m.Dir, "desktop-login")
	if err := atomic(login, []byte("test fixture")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(login)
	if err != nil {
		t.Fatal(err)
	}
	s, err := m.settings()
	if err != nil || s.Enabled || m.checkManual(s, info) != nil {
		t.Fatal("manual run should be allowed without a schedule", err)
	}
	day := Day{Date: time.Now().Format("2006-01-02"), Attempted: true, Probes: maxDailyProbes}
	path := filepath.Join(m.Dir, "desktop-day.json")
	if err := jsonSave(path, day); err != nil {
		t.Fatal(err)
	}
	q := readSession{m: m}
	unlock, err := m.acquire()
	if err != nil {
		t.Fatal(err)
	}
	_, err = q.runNow(t.Context(), s, info, 42)
	unlock()
	if err == nil || q.blocked != nil {
		t.Fatal("did not respect active task")
	}
	base := s
	s.AutoBuyGifts = true
	if err := m.checkManual(s, info); err == nil {
		t.Fatal("accepted unsaved settings")
	}
	if _, err := m.save(base, s); err != nil {
		t.Fatal(err)
	}
	s, err = m.settings()
	if err != nil || !s.AutoBuyGifts || m.checkManual(s, info) != nil {
		t.Fatal("saved manual option not applied", err)
	}
	if err := atomic(login, []byte("new test fixture")); err != nil {
		t.Fatal(err)
	}
	if err := m.checkManual(s, info); err == nil {
		t.Fatal("accepted a changed login")
	}
	if got, err := readJSON(path, Day{}); err != nil || got != day {
		t.Fatal("manual check changed the schedule", got, err)
	}
}

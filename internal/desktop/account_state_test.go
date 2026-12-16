package desktop

import (
	"errors"
	"github.com/egoist/mygo/ui"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	m.cacheAccount(Snapshot{Nickname: "样例昵称", AvatarID: 400101, Balance: 25791, Claimed: true})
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
	if e := x.Click("下次执行"); e != nil {
		t.Fatal(e)
	}
	if x.HasText("停用定时") || x.HasText("样例昵称") {
		t.Fatal("home status leaked into settings", x.Texts())
	}
	if s := claimLabel(AccountView{Claimed: true, Updated: time.Now().AddDate(0, 0, -1)}, time.Now(), Settings{}, nil); s != "待刷新" {
		t.Fatal(s)
	}
}

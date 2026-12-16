package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAssistantKeepsFreshStateSeparate(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("APPDATA", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	oldName := "MajsoulRevive"
	if runtime.GOOS == "linux" {
		oldName = "majsoul-revive"
	}
	oldRoot := filepath.Join(base, oldName)
	if err = os.MkdirAll(oldRoot, 0700); err != nil {
		t.Fatal(err)
	}
	oldSettings := filepath.Join(oldRoot, "desktop-settings.json")
	if err = os.WriteFile(oldSettings, []byte(`{"Enabled":true,"Buy":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(oldRoot, "desktop-login"), []byte("fake legacy credential"), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := newManager()
	if err != nil || m.Dir != filepath.Join(base, "majsoul-assistant") {
		t.Fatalf("new root %q: %v", m.Dir, err)
	}
	s, err := m.settings()
	if err != nil || s.Enabled || s.Buy || s.BuyBlue || s.MonthTicket {
		t.Fatalf("old settings inherited: %+v, %v", s, err)
	}
	if v, err := m.credential(); len(v) != 0 || err == nil {
		t.Fatal("old credential inherited")
	}
	if got, err := os.ReadFile(oldSettings); err != nil || string(got) != `{"Enabled":true,"Buy":true}` {
		t.Fatal("old workspace changed")
	}
	if !strings.Contains(launchConfig("/test"), "io.github.yuelioi.majsoul-assistant") ||
		windowsName != "MajsoulAssistant" || linuxUnit != "majsoul-assistant" {
		t.Fatal("scheduler identity inconsistent")
	}
}

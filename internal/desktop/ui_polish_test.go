package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSaveStatusIsInlineAndPersists(t *testing.T) {
	m := Manager{t.TempDir()}
	x := ui.NewTester(func() { deskView(m, true) }, 530, 500)
	defer x.Close()
	if e := x.Click("设置"); e != nil {
		t.Fatal(e)
	}
	if e := x.Click("错过后当天补领"); e != nil {
		t.Fatal(e)
	}
	if !x.HasText("有未保存的修改") {
		t.Fatal(x.Texts())
	}
	before, ok := x.Find("保存设置")
	if !ok {
		t.Fatal("cannot find save button")
	}
	if e := x.Click("保存设置"); e != nil {
		t.Fatal(e)
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline) && !x.HasExactText("已保存"); {
		time.Sleep(5 * time.Millisecond)
		x.Frame()
	}
	if !x.HasExactText("已保存") || x.HasText("关闭提示") || x.HasText("有未保存的修改") {
		t.Fatal(x.Texts())
	}
	if after, _ := x.Find("保存设置"); before != after {
		t.Fatal("save moved", before, after)
	}
	if persisted, err := m.settings(); err != nil || persisted.CatchUp {
		t.Fatal("save did not persist change", err)
	}
}

func TestDesktopPreview(t *testing.T) {
	dir := os.Getenv("MAJSOUL_UI_PREVIEW_DIR")
	if dir == "" {
		return
	}
	m := Manager{t.TempDir()}
	account := testAccount(25791)
	account.Nickname, account.Claimed = "示例玩家", true
	if err := m.cacheAccount(account); err != nil {
		t.Fatal(err)
	}
	if err := m.log("今天已经领取，未操作", true); err != nil {
		t.Fatal(err)
	}
	if err := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), Settings{Mode: "fixed", Start: "20:00", End: "22:00", Enabled: true, CatchUp: true}); err != nil {
		t.Fatal(err)
	}
	x := ui.NewTester(func() { deskView(m, true) }, 600, 580)
	defer x.Close()
	write := func(name string) {
		t.Helper()
		f, e := os.Create(filepath.Join(dir, name+".png"))
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		if e = png.Encode(f, x.Image()); e != nil {
			t.Fatal(e)
		}
	}
	write("account")
	if e := x.Click("设置"); e != nil {
		t.Fatal(e)
	}
	write("settings")
	if e := x.Click("帮助"); e != nil {
		t.Fatal(e)
	}
	write("help")
	x.SetDark(true)
	write("help-dark")
	if e := x.Click("首页"); e != nil {
		t.Fatal(e)
	}
	write("home-dark")
	x.Resize(530, 500)
	if e := x.Click("设置"); e != nil {
		t.Fatal(e)
	}
	if e := x.Click("随机时段"); e != nil {
		t.Fatal(e)
	}
	write("settings-small-dark")
}

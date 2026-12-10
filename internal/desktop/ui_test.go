package desktop

import (
	"github.com/egoist/mygo/ui"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestRedesignedTabs(t *testing.T) {
	m := Manager{t.TempDir()}
	screen := ui.NewTester(func() { deskView(m, true) }, 600, 610)
	inspect := func(name string) {
		d := os.Getenv("MAJSOUL_SCREENSHOT_DIR")
		if d == "" {
			return
		}
		f, e := os.Create(filepath.Join(d, name+".png"))
		if e != nil {
			t.Fatal(e)
		}
		e = png.Encode(f, screen.Image())
		_ = f.Close()
		if e != nil {
			t.Fatal(e)
		}
	}
	if !screen.HasText("登录授权") || screen.HasText("自动购买绿色礼物") {
		t.Fatal(screen.Texts())
	}
	if screen.HasText("手动维护") || screen.HasText("立即领取") {
		t.Fatal("old panel present")
	}
	inspect("account")
	if e := screen.Click("设置"); e != nil {
		t.Fatal(e)
	}
	if !screen.HasText("领取时间") || !screen.HasText("自动购买绿色礼物") || screen.HasText("登录授权") {
		t.Fatal(screen.Texts())
	}
	if _, ok := screen.Find("结束时间"); ok {
		t.Fatal("unexpected end field")
	}
	inspect("settings")
	if e := screen.Click("随机时段"); e != nil {
		t.Fatal(e)
	}
	if _, ok := screen.Find("结束时间"); !ok {
		t.Fatal(screen.Texts())
	}
	inspect("settings-random")
	screen.SetDark(true)
	inspect("settings-dark")
	if e := screen.Click("首页"); e != nil {
		t.Fatal(e)
	}
	if !screen.HasText("验证并保存") || screen.HasText("手动维护") {
		t.Fatal(screen.Texts())
	}
}

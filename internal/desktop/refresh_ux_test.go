package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
)

func TestGatewayPublicCacheFreshnessAndFailure(t *testing.T) {
	c := &discoveryCache{}
	loads := 0
	get := func(context.Context) (majsoul.Gateway, error) {
		loads++
		if loads == 1 {
			return majsoul.Gateway{}, errors.New("offline")
		}
		return majsoul.Gateway{Web: "0.11.252.w", URL: "https://game.maj-soul.com", Package: catalog.PackageVersion}, nil
	}
	if _, e := c.get(context.Background(), get); e == nil {
		t.Fatal("failed load must not be cached")
	}
	if _, e := c.get(context.Background(), get); e != nil {
		t.Fatal(e)
	}
	if _, e := c.get(context.Background(), get); e != nil || loads != 2 {
		t.Fatal(e, loads)
	}
	c.clear()
	if _, e := c.get(context.Background(), get); e != nil || loads != 3 {
		t.Fatal("cache invalidation failed", e, loads)
	}
	c.mu.Lock()
	c.expires = time.Now().Add(-time.Second)
	c.mu.Unlock()
	if _, e := c.get(context.Background(), get); e != nil || loads != 4 {
		t.Fatal("expired entry reused", e, loads)
	}
}
func TestSettingsSaveHasFixedFooter(t *testing.T) {
	m := Manager{t.TempDir()}
	x := ui.NewTester(func() { deskView(m, true) }, 530, 500)
	if e := x.Click("设置"); e != nil {
		t.Fatal(e)
	}
	if e := x.Click("随机时段"); e != nil {
		t.Fatal(e)
	}
	before, ok := x.Find("保存设置")
	if !ok || before.Y+before.H > 500 {
		t.Fatal("save clipped", before, ok)
	}
	x.Wheel(ui.Point{X: 300, Y: 360}, 0, -450, true, 0)
	after, ok := x.Find("保存设置")
	if !ok || before != after {
		t.Fatal("save moved with scroll", before, after)
	}
}
func TestAccountDoesNotEchoManualResultAndNoticeDismisses(t *testing.T) {
	m := Manager{t.TempDir()}
	account := testAccount(25791)
	account.Nickname, account.Claimed = "假测试账号", true
	if err := m.cacheAccount(account); err != nil {
		t.Fatal(err)
	}
	if e := m.log("余额 25791 铜币 · 今天已领取", true); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(m.Dir, "desktop-settings.json"), []byte("broken"), 0600); e != nil {
		t.Fatal(e)
	}
	x := ui.NewTester(func() { deskView(m, true) }, 600, 610)
	if !x.HasText("25,791") || x.HasText("余额 25791 铜币") || x.HasText("最近自动运行") {
		t.Fatal(x.Texts())
	}
	if e := x.Click("关闭提示"); e != nil {
		t.Fatal(e)
	}
	if x.HasText("设置读取失败") || x.HasText("关闭提示") {
		t.Fatal("notice persisted", x.Texts())
	}
}

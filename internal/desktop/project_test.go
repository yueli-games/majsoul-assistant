package desktop

import (
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiskConfigStrictAndDoesNotExpire(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.json")
	now := time.Now()
	good := gatewayConfig{version: "0.11.252.w", url: "https://game.maj-soul.com"}
	saveCachedGateway(path, good, now)
	if v, ok := readCachedGateway(path, now.Add(time.Second)); !ok || v != good {
		t.Fatal(v, ok)
	}
	if v, ok := readCachedGateway(path, now.AddDate(1, 0, 0)); !ok || v != good {
		t.Fatal("old valid cache should still be accepted", v, ok)
	}
	saveCachedGateway(path, gatewayConfig{version: good.version, url: "https://maj-soul.com.example.net"}, now)
	if _, ok := readCachedGateway(path, now); ok {
		t.Fatal("non-MajSoul cached URL accepted")
	}
	if e := os.WriteFile(path, []byte(strings.Repeat("x", 4097)), 0600); e != nil {
		t.Fatal(e)
	}
	if _, ok := readCachedGateway(path, now); ok {
		t.Fatal("oversized cache accepted")
	}
}
func TestOnlyHomeShowsScheduleHistory(t *testing.T) {
	m := Manager{t.TempDir()}
	m.cacheAccount(Snapshot{Nickname: "示例玩家", Balance: 25791, Claimed: true})
	if e := m.log("今天已经领取，未操作", true); e != nil {
		t.Fatal(e)
	}
	x := ui.NewTester(func() { deskView(m, true) }, 600, 650)
	if !x.HasText("示例玩家") || x.HasText("非官方工具") || !x.HasText("上次运行") || !x.HasText("今天已经领取，未操作") {
		t.Fatal(x.Texts())
	}
	if e := x.Click("设置"); e != nil {
		t.Fatal(e)
	}
	if x.HasText("上次运行") || x.HasText("示例玩家") || x.HasText("25,791") {
		t.Fatal(x.Texts())
	}
	if b, ok := x.Find("保存设置"); !ok || b.Y+b.H > 650 {
		t.Fatal("save outside footer", b, ok)
	}
	if e := x.Click("帮助"); e != nil {
		t.Fatal(e)
	}
	if x.HasText("上次运行") || !x.HasText("账户风险") || !x.HasText("定时领取") || x.HasText("昨天") {
		t.Fatal(x.Texts())
	}
}

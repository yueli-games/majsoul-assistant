package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
)

func TestDiskConfigStrictAndDoesNotExpire(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.json")
	now := time.Now()
	good := majsoul.Gateway{Web: "0.11.252.w", URL: "https://game.maj-soul.com", Package: catalog.PackageVersion}
	saveCachedGateway(path, good, now)
	if v, ok := readCachedGateway(path, now.Add(time.Second)); !ok || v != good {
		t.Fatal(v, ok)
	}
	if v, ok := readCachedGateway(path, now.AddDate(1, 0, 0)); !ok || v != good {
		t.Fatal("old valid cache should still be accepted", v, ok)
	}
	good.Resource, good.BundleHash = "0.16.877", strings.Repeat("af", 20)
	saveCachedGateway(path, good, now)
	if v, ok := readCachedGateway(path, now); !ok || v != good {
		t.Fatal("resource metadata did not survive restart", v, ok)
	}
	for _, bad := range []majsoul.Gateway{
		{Web: good.Web, URL: good.URL, Package: good.Package, Resource: good.Resource, BundleHash: "oops"},
		{Web: good.Web, URL: good.URL, Package: good.Package, Resource: good.Web, BundleHash: good.BundleHash},
		{Web: good.Web, URL: "https://maj-soul.com.example.net", Package: good.Package},
		{Web: good.Web, URL: good.URL, Package: "0.0.0"},
		{Web: "malformed", URL: good.URL, Package: good.Package},
	} {
		saveCachedGateway(path, bad, now)
		if _, ok := readCachedGateway(path, now); ok {
			t.Fatal("untrusted gateway accepted", bad)
		}
	}
	if e := os.WriteFile(path, []byte(strings.Repeat("x", 4097)), 0600); e != nil {
		t.Fatal(e)
	}
	if _, ok := readCachedGateway(path, now); ok {
		t.Fatal("oversized cache accepted")
	}
}
func TestScheduleHistoryDetails(t *testing.T) {
	m := Manager{t.TempDir()}
	account := testAccount(25791)
	account.Nickname, account.Claimed = "示例玩家", true
	if err := m.cacheAccount(account); err != nil {
		t.Fatal(err)
	}
	const result = "今天已经领取，未操作"
	if e := m.log(result, true); e != nil {
		t.Fatal(e)
	}
	x := ui.NewTester(func() { deskView(m, true) }, 600, 650)
	defer x.Close()
	if !x.HasText("示例玩家") || x.HasText(result) {
		t.Fatal(x.Texts())
	}
	if e := x.Click("设置"); e != nil {
		t.Fatal(e)
	}
	if e := x.Click("运行记录"); e != nil {
		t.Fatal(e)
	}
	if !x.HasText(result) {
		t.Fatal("saved schedule result missing", x.Texts())
	}
	if e := x.Click("返回"); e != nil {
		t.Fatal(e)
	}
	if x.HasText(result) || x.HasText("示例玩家") || x.HasText("25,791") {
		t.Fatal(x.Texts())
	}
	if _, ok := x.Find("保存设置"); !ok {
		t.Fatal("cannot save schedule settings")
	}
	if e := x.Click("帮助"); e != nil {
		t.Fatal(e)
	}
	if x.HasText(result) || x.HasText("示例玩家") {
		t.Fatal(x.Texts())
	}
}

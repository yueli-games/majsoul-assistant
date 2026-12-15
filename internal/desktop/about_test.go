package desktop

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAboutLinksOpenAuthorPages(t *testing.T) {
	m := Manager{t.TempDir()}
	x := ui.NewTester(func() { deskView(m, true) }, 530, 500)
	defer x.Close()
	if x.HasText("月离万事屋") {
		t.Fatal("author links should be in help")
	}
	if e := x.Click("帮助"); e != nil {
		t.Fatal(e)
	}
	x.Scroll(ui.Point{X: 250, Y: 340}, 0, 600)
	for _, label := range []string{"GitHub", "月离万事屋", "B站"} {
		if e := x.Click(label); e != nil {
			t.Fatal(e)
		}
	}
	want := []string{"https://github.com/yueli-games/majsoul-assistant", "https://www.yuelili.com/", "https://space.bilibili.com/4279370"}
	if got := x.OpenedURLs(); !slices.Equal(got, want) {
		t.Fatalf("opened %v; want %v", got, want)
	}
}

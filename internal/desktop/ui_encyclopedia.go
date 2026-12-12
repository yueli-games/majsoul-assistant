package desktop

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// This browser is independent of all account results. A picture appearing
// here makes no statement about ownership, balance or available stock.
func (d *desk) offlineGallery(l layout) {
	g := d.gallery
	ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Justify(s.Center)).Children(func() {
		ui.Column().Style(flex(), s.MaxWidth(1140), s.Height(s.Fill), s.Padding(l.height(15, 21), l.width(16, 24, 31), l.height(14, 20)), s.Gap(l.height(7, 12))).Draw(frame(panel)).Children(func() {
			ui.Row().Style(fullRow(l.width(6, 11, 14)), s.NoShrink(true)).Children(func() {
				if !l.narrow {
					sprite(bookIcon, l.height(39, 49))
				}
				ui.Text("离线图鉴").Style(heading(l.width(19, 23, 28)))
				if !l.medium {
					ui.Text("仅浏览本机图片，不登录游戏").Style(s.FontSize(14), s.TextColor(soft))
				}
				ui.Box().Style(flex())
				ui.Column().Style(s.Width(l.width(213, 273, 321))).Children(func() {
					choices(g.tab, "装扮", "道具", "礼物")
				})
				ui.Show(func() bool { return !g.ready.Get() }, func() {
					button("图鉴缓存", sun, 35, 14, func() { d.open(helpPage) }, s.Padding(0, 9))
				})
			})
			divider()
			ui.DynamicOn(g.tab.Get, func(tab int) {
				var ids []uint64
				for id, art := range artwork {
					group := 0
					if art.Character == 0 {
						group = 1
						if items[id].Category == 2 {
							group = 2
						}
					}
					if group == tab {
						ids = append(ids, id)
					}
				}
				slices.Sort(ids)
				if tab == 0 {
					d.offlineSkins(l, ids)
				} else {
					g.offlineItems(l, ids, g.search[tab])
				}
			})
		})
	})
}

func (d *desk) offlineSkins(l layout, ids []uint64) {
	g := d.gallery
	q := g.search[0]
	visible := searchIndex(q, len(ids), func(i int) (uint64, string) {
		a := artwork[ids[i]]
		p := profiles[a.Character]
		return ids[i], fmt.Sprintf("%s %s %s %d", p.Name, a.Name, p.CV, a.Character)
	}, nil)
	chosen := ui.NewMemo(func() uint64 {
		hits, id := visible.Get(), g.chosen.Get()
		if len(hits) == 0 {
			return 0
		}
		for _, i := range hits {
			if ids[i] == id {
				return id
			}
		}
		return ids[hits[0]]
	})
	dir, axis := s.Horizontal, s.Of(flex(), s.Height(s.Fill))
	if l.narrow {
		dir, axis = s.Vertical, s.Of(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	}
	ui.Box().Style(s.Direction(dir), s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(l.width(8, 13, 20))).Children(func() {
		ui.DynamicOn(chosen.Get, func(id uint64) {
			if id != 0 {
				d.characterPanel(l, characterProfile(artwork[id].Character), false, id)
			}
		})
		ui.Column().Style(axis, s.Gap(l.height(7, 11))).Children(func() {
			ui.Row().Style(fullRow(10), s.NoShrink(true)).Children(func() {
				searchBox(q, "搜索雀士、装扮、配音或编号", visible, len(ids))
			})
			cols, h := rosterSize(l, len(ids))
			if !l.narrow && !l.large {
				cols++
			}
			cardGrid("全部装扮", visible.Get, cols, h, l.width(7, 9, 11), func(i int) {
				id := ids[i]
				a := artwork[id]
				p := profiles[a.Character]
				title, tag := a.Name, p.Name
				if p.InitialSkin == id {
					title, tag = p.Name, ""
				}
				d.portraitCard(l, id, title, tag, h, func() bool { return chosen.Get() == id }, func() { g.chosen.Set(id) }, nil)
			})
		})
	})
}

func galleryItemName(id uint64) string {
	switch id {
	case copperPicture:
		return "铜币"
	case jadePicture:
		return "辉玉"
	}
	return items[id].Name
}

func (g *galleryView) offlineItems(l layout, ids []uint64, q *ui.Signal[string]) {
	// Keep the fixed catalog searchable, including retired event items.
	slices.SortStableFunc(ids, func(a, b uint64) int {
		expiredA := strings.Contains(items[a].Name, "已过期")
		expiredB := strings.Contains(items[b].Name, "已过期")
		if expiredA == expiredB {
			return 0
		}
		if expiredA {
			return 1
		}
		return -1
	})
	visible := searchIndex(q, len(ids), func(i int) (uint64, string) {
		return ids[i], galleryItemName(ids[i])
	}, nil)
	ui.Row().Style(fullRow(10), s.NoShrink(true)).Children(func() {
		searchBox(q, "搜索物品名称或编号", visible, len(ids))
	})
	cols, height := int(l.width(4, 5, 7)), l.height(113, 139)
	if l.large {
		height = 161
	}
	cardGrid("物品图鉴", visible.Get, cols, height, l.width(7, 10, 12), func(i int) {
		id := ids[i]
		itemFrame(id, height, func() {
			g.icon(id, height-57)
			itemLabel(l, id, galleryItemName(id))
			ui.Text(fmt.Sprintf("#%d", id)).Style(s.FontSize(12), s.TextColor(soft))
		})
	})
}

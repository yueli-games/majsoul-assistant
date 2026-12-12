package desktop

import (
	"fmt"
	"maps"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (d *desk) characterView(l layout, v characterInfo) {
	// The server list contains owned characters only. Never use a catalog
	// entry to infer the user's contract, bond level, or equipped costume.
	owned := len(v.Characters)
	list := slices.Clone(v.Characters)
	seen := make(map[uint64]bool, owned)
	for _, x := range list {
		seen[x.ID] = true
	}
	for _, id := range slices.Sorted(maps.Keys(profiles)) {
		if !seen[id] {
			list = append(list, characterProfile(id))
		}
	}
	ui.DynamicOn(func() bool { return d.allCharacters.Get() || owned == 0 }, func(all bool) {
		rows := list
		if !all {
			rows = rows[:owned]
		}
		d.roster(l, v, rows, all)
	})
}

func (d *desk) roster(l layout, v characterInfo, rows []character, all bool) {
	owned := len(v.Characters)
	selected := ui.NewMemo(func() int {
		id := d.characterID.Get()
		return max(0, slices.IndexFunc(rows, func(x character) bool { return x.ID == id }))
	})
	visible := searchIndex(d.characterSearch, len(rows), func(i int) (uint64, string) { return rows[i].ID, rows[i].Name }, nil)
	// Small windows place the dossier above the grid instead of beside it.
	dir := s.Horizontal
	axis := s.Of(flex(), s.Height(s.Fill))
	if l.narrow {
		dir = s.Vertical
		axis = s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
	}
	ui.Box().Style(s.Direction(dir), s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(l.width(9, 13, 21))).Children(func() {
		ui.Dynamic(func() {
			i := selected.Get()
			d.characterPanel(l, rows[i], i < owned, d.previewSkin.Get())
		})
		ui.Column().Style(axis, s.Gap(l.height(7, 11))).Children(func() {
			if !l.narrow {
				stats(l, stat{"拥有", fmt.Sprint(owned)}, stat{"契约", fmt.Sprint(v.Contracts)}, stat{"送礼", fmt.Sprintf("%d/%d", v.Sent, v.Limit)})
			}
			ui.Show(func() bool { return d.previewSkin.Get() != 0 }, func() {
				ui.DynamicOn(selected.Get, func(i int) { d.costumes(l, rows[i], v.Skins, i < owned) })
			}, func() {
				ui.Row().Style(fullRow(l.width(6, 8, 11)), s.NoShrink(true)).Children(func() {
					label := "搜索雀士名称或编号"
					if l.narrow {
						label = "名字或编号"
					}
					searchBox(d.characterSearch, label, visible, len(rows))
					if l.narrow {
						ui.Text(fmt.Sprintf("契约 %d  送礼 %d/%d", v.Contracts, v.Sent, v.Limit)).Style(s.TextColor(soft), s.FontSize(12))
					}
					if owned > 0 {
						dest := "全图鉴"
						if all {
							dest = "已拥有"
						}
						button(dest, azure, 36, l.width(13, 14, 15), func() {
							d.characterSearch.Set("")
							d.allCharacters.Set(!all)
						}, s.Padding(0, l.width(9, 12, 14)))
					}
				})
				cols, height := rosterSize(l, len(rows))
				cardGrid("雀士名册", visible.Get, cols, height, l.width(7, 8, 11), func(i int) {
					x := rows[i]
					skin := x.SkinID
					badge := ""
					if i >= owned {
						skin = profiles[x.ID].InitialSkin
						badge = "未拥有"
					} else if x.Main {
						badge = "出战"
					}
					name := labeledItem(x.ID, x.Name)
					d.portraitCard(l, skin, name, badge, height, func() bool { return selected.Get() == i }, func() { d.characterID.Set(x.ID) }, func() {
						if i >= owned {
							return
						}
						ui.Row().Style(s.Position(s.Absolute), s.Left(3), s.Top(3), s.Padding(1, 5, 1, 2), s.Align(s.Center), s.Gap(1), s.Background(ink.Alpha(.86)), s.Radius(9)).Children(func() {
							rewardIcon(8, 19)
							ui.Text(fmt.Sprint(x.Bond)).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(cream))
						})
					})
				})
			})
		})
	})
}

func rosterSize(l layout, n int) (int, float32) {
	cols := int(l.width(3, 3, 4))
	h := l.height(l.width(115, 104, 110), l.width(132, 119, 138))
	if l.large {
		cols, h = 5, 166
	}
	if n <= 3 && !l.narrow {
		cols = max(2, n)
		h = l.height(166, l.width(164, 193, 222))
		if l.large {
			h = 295
		}
	}
	return cols, h
}

func (d *desk) costumes(l layout, x character, unlocked []uint64, owned bool) {
	ids := make([]uint64, 0, 8)
	for id, meta := range artwork {
		if meta.Character == x.ID {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	ui.Row().Style(fullRow(8), s.NoShrink(true)).Children(func() {
		button("返回名册", azure, 36, l.width(13, 14, 15), func() { d.previewSkin.Set(0) })
		ui.Text("装扮预览").Style(heading(l.width(15, 16, 19)), s.TextColor(gold))
		ui.Text("不会更换游戏装扮").Style(flex(), s.FontSize(l.width(12, 12, 14)), s.TextColor(soft), s.TextAlign(s.End))
	})
	cols, h := rosterSize(l, len(ids))
	indices := make([]int, len(ids))
	for i := range indices {
		indices[i] = i
	}
	cardGrid("装扮图鉴", func() []int { return indices }, cols, h, l.width(7, 8, 11), func(i int) {
		id := ids[i]
		state := "图鉴"
		if owned && id == x.SkinID {
			state = "当前"
		} else if slices.Contains(unlocked, id) || owned && id == profiles[x.ID].InitialSkin {
			state = "持有"
		}
		name := artwork[id].Name
		if id == profiles[x.ID].InitialSkin {
			name = "初始装扮"
		}
		d.portraitCard(l, id, name, state, h, func() bool { return d.previewSkin.Get() == id }, func() { d.previewSkin.Set(id) }, nil)
	})
}

func (d *desk) portraitCard(l layout, skin uint64, name, badge string, height float32, active func() bool, click, extra func()) {
	ui.ButtonBase().Label(name).Tooltip(fmt.Sprintf("%s   #%d", name, skin)).
		OnClick(click).
		Style(flex(), s.Height(height), s.Padding(2), s.Radius(10), s.BorderWidth(1), s.BorderColor(gold.Alpha(.48)), s.Background(ink), s.Cursor(s.CursorPointer),
			s.Hover(s.BorderColor(cream), s.Background(bronze)), s.When(active, s.BorderColor(gold), s.Background(gold))).
		Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(4, 5, 5), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				d.gallery.portrait(skin, true)
				if extra != nil {
					extra()
				}
				if badge != "" {
					color := plum.top
					if badge == "图鉴" || badge == "未拥有" {
						color = ink.Alpha(.78)
					}
					ui.Text(badge).Style(s.Position(s.Absolute), s.Right(3), s.Top(3), s.MaxWidth(s.Percent(94)), s.SingleLine(true), s.FontSize(12), s.Padding(3, 6), s.Radius(5), s.Background(color), s.TextColor(gold)).TooltipTruncated()
				}
				ui.Text(name).Style(s.Width(s.Fill), s.TextAlign(s.Center), heading(l.width(14, 14, 16)), s.TextColor(cream)).TooltipTruncated()
			})
		})
}

// Paint only a verified local bitmap. A translucent portrait sits over
// a plum and gold ground, with a quiet strip behind the name.
func (g *galleryView) portrait(id uint64, caption bool) {
	ui.DynamicOn(g.ready.Get, func(bool) {
		img := g.image(id)
		ui.Box().Style(backdrop(), s.Radius(7), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center)).IgnoreInput(true).
			Draw(func(p *ui.Painter, r ui.Rect) {
				if r.W <= 0 || r.H <= 0 {
					return
				}
				p.Clip(r, 7, func() {
					p.FillGradient(r, ui.LinearGradient{Angle: 145, From: s.Hex("#ac6881"), To: s.Hex("#363159")}, 7)
					if img != nil {
						p.Image(img, r, ui.Cover)
					}
					if caption {
						band := min(r.H*.47, 73)
						p.FillGradient(ui.Rect{X: r.X, Y: r.Y + r.H - band, W: r.W, H: band}, ui.LinearGradient{Angle: 180, From: ink.Alpha(0), To: ink.Alpha(.97)}, 0)
					}
				})
			}).Children(func() {
			if img == nil {
				ui.Text(g.missing(id)).Style(s.TextColor(soft), s.FontSize(13))
			}
		})
	})
}

func (d *desk) characterPanel(l layout, x character, owned bool, preview uint64) {
	meta := profiles[x.ID]
	offline := d.page.Peek() == galleryPage
	name := labeledItem(x.ID, x.Name)
	skin := x.SkinID
	contract, tint := "未契约", soft
	if x.Contract {
		contract, tint = "已契约", jade
	}
	if !owned {
		skin = meta.InitialSkin
		contract = "未拥有"
	}
	state := ""
	if owned && x.Main {
		state = "出战中"
	}
	if preview != 0 {
		skin = preview
		state = "预览中"
		if preview != meta.InitialSkin {
			name += " · " + artwork[preview].Name
		}
	}
	if offline {
		contract = ""
		state = "初始装扮"
		if preview != meta.InitialSkin {
			state = "装扮"
		}
	}
	width := l.width(118, 215, 268)
	if l.large {
		width = 324
		if offline {
			width = 360
		}
	}
	axis := s.Of(s.Width(width), s.Height(s.Fill), s.MaxHeight(width*1.16+178), s.Direction(s.Vertical))
	photo := s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.MaxHeight(width*1.16))
	details := s.Of(s.Width(s.Fill), s.Grow(0), s.Padding(l.height(3, 6), l.width(4, 6, 11)))
	if l.narrow {
		width = l.height(107, 135)
		axis = s.Of(s.Width(s.Fill), s.Height(width+12), s.Direction(s.Horizontal))
		photo = s.Of(s.Width(width), s.Height(s.Fill))
		details = s.Of(flex(), s.Height(s.Fill), s.Padding(0, 5))
	}
	tip := fmt.Sprintf("雀士 #%d", x.ID)
	if skin != 0 {
		tip += fmt.Sprintf("   装扮 #%d  %s", skin, artwork[skin].Name)
	}
	ui.Box().Style(axis, s.Gap(l.height(4, 7)), s.NoShrink(true), s.Padding(5), s.Background(s.Hex("#342239")), s.BorderColor(gold.Alpha(.8)), s.BorderWidth(1), s.Radius(11)).
		Tooltip(tip).Children(func() {
		ui.Column().Style(photo, s.Align(s.Center), s.Justify(s.End), s.Padding(6), s.Background(ink), s.Radius(7)).Children(func() {
			d.gallery.portrait(skin, !l.narrow)
			if state != "" {
				ui.Text(state).Style(s.Position(s.Absolute), s.Top(6), s.Left(6), s.Padding(4, 9), s.Radius(6), s.Background(plum.top.Alpha(.93)), s.TextColor(gold), s.FontSize(l.width(12, 13, 14)))
			}
			if !l.narrow {
				ui.Text(name).Style(heading(l.width(17, 21, 25)), s.Width(s.Fill), s.TextAlign(s.Center), s.TextColor(cream)).TooltipTruncated()
			}
		})
		ui.Column().Style(details, s.Justify(s.Center), s.Gap(l.height(2, l.width(4, 5, 7)))).Children(func() {
			font := l.width(13, 14, 16)
			if l.narrow {
				ui.Row().Style(fullRow(6)).Children(func() {
					ui.Text(name).Style(flex(), heading(17), s.TextColor(cream)).TooltipTruncated()
					if !offline {
						ui.Text(contract).Style(s.TextColor(tint), s.FontSize(font))
					}
				})
			}
			ui.Row().Style(fullRow(l.width(4, 4, 6))).Children(func() {
				if owned {
					rewardIcon(8, l.width(21, 24, 29))
					ui.Text(fmt.Sprintf("羁绊 %d", x.Bond)).Style(heading(l.width(14, 16, 18)), s.TextColor(peach))
					ui.Text(fmt.Sprintf("经验 %d", x.Experience)).Style(flex(), s.FontSize(l.width(12, 12, 14)), s.TextColor(soft), s.SingleLine(true)).TooltipTruncated()
				} else if offline {
					ui.Text(fmt.Sprintf("装扮 #%d", skin)).Style(flex(), s.FontSize(font), s.TextColor(soft))
				} else {
					ui.Text(fmt.Sprintf("雀士 #%d", x.ID)).Style(flex(), s.TextColor(soft), s.FontSize(font))
				}
				if !l.narrow && !offline {
					ui.Text(contract).Style(s.TextColor(tint), s.FontSize(l.width(12, 13, 15)))
				}
			})
			if x.CV != "" {
				ui.Row().Style(fullRow(6)).Children(func() {
					ui.Text("配音").Style(s.FontSize(font), s.TextColor(gold))
					ui.Text(x.CV).Style(flex(), s.SingleLine(true), s.FontSize(font), s.TextColor(cream)).TooltipTruncated()
					if x.Birthday != "" && l.narrow {
						ui.Text("生日 "+x.Birthday).Style(s.FontSize(12), s.TextColor(soft))
					}
				})
			}
			if x.Birthday != "" && !l.narrow {
				ui.Row().Style(fullRow(6)).Children(func() {
					ui.Text("生日").Style(s.TextColor(gold), s.FontSize(font))
					ui.Text(x.Birthday).Style(s.TextColor(cream), s.FontSize(font))
				})
			}
			if meta.Favorite > 0 {
				ui.Row().Style(fullRow(6)).Children(func() {
					ui.Text("喜好").Style(s.FontSize(font), s.TextColor(gold))
					d.gallery.icon(303002+uint64(meta.Favorite)*10, l.width(24, 29, 35))
					ui.Text(x.Favorite).Style(flex(), s.FontSize(font), s.SingleLine(true), s.TextColor(cream)).TooltipTruncated()
					if offline {
						q := d.gallery.search[0]
						ui.Show(func() bool { return q.Get() == x.Name }, func() {
							button("看全部", azure, l.height(25, 30), l.width(12, 13, 14), func() { q.Set("") }, s.Padding(0, 9))
						}, func() {
							button("只看这位", dark, l.height(25, 30), l.width(12, 13, 14), func() { q.Set(x.Name) }, s.Padding(0, 9))
						})
					} else if preview == 0 {
						button("装扮", dark, l.height(25, 30), l.width(12, 13, 14), func() {
							if owned && artwork[x.SkinID].Character == x.ID {
								d.previewSkin.Set(x.SkinID)
								return
							}
							d.previewSkin.Set(meta.InitialSkin)
						}, s.Padding(0, 12))
					}
				})
			}
		})
	})
}

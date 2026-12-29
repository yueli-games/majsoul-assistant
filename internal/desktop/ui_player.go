package desktop

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var starIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24"><path fill="currentColor" d="M12 0.7L15.5 8.1L23.7 9.25L17.8 15L19.2 23L12 19.2L4.8 23L6.2 15L0.3 9.25L8.5 8.1Z"/></svg>`))

func (d *desk) playerCard(l layout) {
	h := l.height(55, 74)
	face := h - 2
	if l.narrow {
		face = min(face, 59)
	}
	width := s.Of(s.Width(l.width(0, 346, 382)), s.NoShrink(true))
	if l.narrow {
		width = s.Of(flex(), s.Grow(45), s.MaxWidth(335))
	}
	ui.Row().Style(width, s.Height(h), s.Align(s.Center), s.Gap(l.width(6, 10, 12)), s.Padding(0, l.width(11, 14, 16), 0, 2)).Draw(frame(dark)).Children(func() {
		ui.DynamicOn(func() uint64 { return d.account.Get().AvatarID }, func(id uint64) {
			if id == 0 {
				return
			}
			ui.Box().Style(s.Width(face), s.Height(face), s.NoShrink(true), s.Padding(3), s.Radius(10), s.BorderColor(gold), s.BorderWidth(1.5), s.Background(bronze)).Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(ink), s.Radius(7)).Children(func() {
					d.gallery.portrait(id, false)
				})
			})
		})
		ui.Column().Style(flex(), s.Gap(l.height(1, 5))).Children(func() {
			ui.Row().Style(fullRow(5)).Children(func() {
				ui.Text(func() string {
					v := d.account.Get()
					if v.Updated.IsZero() {
						return "账户已保存"
					}
					if v.Nickname == "" {
						return "未设置昵称"
					}
					return v.Nickname
				}).Style(flex(), heading(l.height(16, l.width(18, 20, 22))), s.TextColor(cream)).TooltipTruncated()
				ui.Show(func() bool { return !d.editing.Get() }, func() {
					button("更换账户", sun, l.height(22, 25), l.width(11, 12, 13), func() {
						d.unscheduleRead()
						d.editing.Set(true)
					}, s.Padding(0, l.width(8, 10, 11))).Disabled(d.working)
				})
			})
			ui.DynamicOn(func() [2]Level { v := d.account.Get(); return [2]Level{v.Four, v.Three} }, func(levels [2]Level) {
				ui.Row().Style(fullRow(l.width(4, 7, 10))).Children(func() {
					if levels[0].ID == 0 && levels[1].ID == 0 {
						ui.Text("暂无段位数据").Style(s.TextColor(soft), s.FontSize(13))
						return
					}
					rankBadge(l, "四", levels[0])
					ui.Box().Style(s.Width(1), s.Height(l.height(14, 18)), s.Background(rule))
					rankBadge(l, "三", levels[1])
				})
			})
		})
	})
}

// Four- and three-player levels have separate progression. Soul ranks
// use their actual Lv number instead of the three-star scale.
func rankBadge(l layout, mode string, level Level) {
	name := levelLabel(level)
	tier, stars := level.tier(), int(level.ID%100)
	colors := [...]s.Color{soft, s.Hex("#bbec87"), s.Hex("#65dbac"), s.Hex("#ffe277"), s.Hex("#ffac62"), s.Hex("#ffa3d2"), blue, blue}
	tint := soft
	if tier < len(colors) {
		tint = colors[tier]
	}
	hasStars := tier >= 1 && tier <= 5 && stars >= 1 && stars <= 3 && strings.HasSuffix(name, "星")
	title := name
	if level.Stale {
		title = "待核实"
		tint = soft
		hasStars = false
	} else if hasStars {
		title = strings.TrimSuffix(name, []string{"", "一星", "二星", "三星"}[stars])
	}
	size := l.height(20, l.width(21, 24, 26))
	ui.Row().Style(flex(), s.Align(s.Center), s.Gap(l.width(3, 5, 6))).Tooltip(fmt.Sprintf("%s麻   %s", mode, name)).Children(func() {
		ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				cx, cy := r.Center().X, r.Center().Y
				rad := r.W * .48
				path := new(ui.Path)
				if mode == "四" {
					path.MoveTo(cx, cy-rad).LineTo(cx+rad, cy).LineTo(cx, cy+rad).LineTo(cx-rad, cy).Close()
				} else {
					path.MoveTo(cx, cy-rad).LineTo(cx+rad, cy+rad*.73).LineTo(cx-rad, cy+rad*.73).Close()
				}
				p.FillPathGradient(path, ui.LinearGradient{Angle: 155, From: tint.Mix(ink, .15), To: tint.Mix(ink, .85)})
				p.StrokePath(path, 1.3, tint)
			}).Children(func() {
			top := float32(0)
			if mode == "三" {
				top = 3
			}
			ui.Text(mode).Style(s.Padding(top, 0, 0), heading(l.width(10, 11, 12)), s.TextColor(cream))
		})
		ui.Text(title).Style(heading(l.width(13, 15, 16)), s.TextColor(tint), s.NoShrink(true)).TooltipTruncated()
		if hasStars {
			ui.Row().Style(s.Align(s.Center), s.Gap(0)).Children(func() {
				for range stars {
					glyph(starIcon, l.width(9, 12, 14), gold)
				}
			})
		}
	})
}

func (d *desk) copperBalance(l layout) {
	ui.Row().IgnoreInput(true).Style(
		s.Height(l.width(35, 40, 45)), s.NoShrink(true), s.Align(s.Center),
		s.Padding(0, l.width(12, 15, 17), 0, 5), s.Gap(l.width(5, 7, 9)),
		s.Background(ink.Alpha(.9)), s.Radius(24), s.BorderWidth(1.5), s.BorderColor(gold),
	).Children(func() {
		d.gallery.icon(copperPicture, l.width(28, 33, 38))
		ui.DynamicOn(func() string {
			v := d.account.Get()
			if v.Updated.IsZero() {
				return "—"
			}
			return balanceText(v.Balance, v.BalanceKnown)
		}, func(amount string) {
			size := l.width(17, 20, 23)
			if l.medium && len(amount) > 9 {
				size = l.width(14, 17, 20)
			}
			ui.Text(amount).Style(s.FontWeight(s.Bold), s.FontSize(size), s.TextColor(gold), s.SingleLine(true))
		})
		if !l.narrow {
			ui.Text("铜币").Style(heading(l.width(12, 14, 16)), s.TextColor(cream))
		}
	})
}

package desktop

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type stat struct{ label, value string }

func stats(l layout, parts ...stat) {
	ui.Row().Style(fullRow(0), s.Padding(l.height(6, 10), 4), s.NoShrink(true), s.BorderColor(rule),
		s.BorderWidth(1), s.Radius(22), s.Background(ink.Alpha(.7))).Children(func() {
		for i, v := range parts {
			if i > 0 {
				ui.Box().Style(s.Width(1), s.Height(19), s.Background(rule))
			}
			ui.Row().Style(flex(), s.Align(s.Center), s.Justify(s.Center), s.Gap(l.width(5, 7, 10))).Children(func() {
				ui.Text(v.label).Style(heading(l.width(13, 16, 18)), s.TextColor(soft))
				ui.Text(v.value).Style(s.FontSize(l.width(16, 19, 23)), s.TextColor(gold), s.FontWeight(s.Bold), s.SingleLine(true)).TooltipTruncated()
			})
		}
	})
}

func tableRow(l layout, head bool, body func()) {
	h := l.height(34, 39)
	color := s.Transparent
	if head {
		color = gold.Alpha(.09)
		h = l.height(29, 34)
	}
	ui.Row().Style(fullRow(l.width(1, 4, 7)), s.MinHeight(h), s.NoShrink(true), s.Padding(0, 4), s.Background(color),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(rule), s.FontSize(l.width(12, 14, 16))).Children(body)
}

func column(label string, width float32, tint s.Color) {
	ui.Text(label).Style(flex(), s.Grow(width), s.TextAlign(s.Center), s.SingleLine(true), s.TextColor(tint)).TooltipTruncated()
}

var placeInk = [4]s.Color{gold, blue, jade, peach}
var placeBg = [4]s.Color{s.Hex("#9c4f7d"), s.Hex("#486691"), s.Hex("#447464"), s.Hex("#94643e")}

func (d *desk) records(l layout, data recordsInfo) {
	filter := ui.NewSignal(0)
	copied := ui.NewSignal("")
	ui.Row().Style(fullRow(9), s.Justify(s.Center)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.MaxWidth(540)).Children(func() { choices(filter, "全部", "四麻", "三麻") })
	})
	ui.DynamicOn(filter.Get, func(index int) {
		var matches []match
		var places [4]int
		sum := 0
		for _, game := range data.Matches {
			if index != 0 && game.Players != 5-index {
				continue
			}
			matches = append(matches, game)
			places[game.Place-1]++
			sum += game.Place
		}
		n := len(matches)
		if data.Excluded > 0 {
			ui.Text(fmt.Sprintf("有 %d 场缺少可用的个人结算，未计入统计。", data.Excluded)).Style(s.FontSize(12), s.TextColor(soft))
		}
		if n == 0 {
			emptyTool(scrollIcon, "没有符合条件的牌谱", "统计范围为最近 30 场，三麻与四麻使用同一批记录。")
			return
		}
		stats(l, stat{"对局", fmt.Sprint(n)}, stat{"平均顺位", fmt.Sprintf("%.2f", float64(sum)/float64(n))},
			stat{"一位率", fmt.Sprintf("%.1f%%", float64(places[0])*100/float64(n))})
		distribution(l, places, n)
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(rule), s.Radius(7)).Children(func() {
			ui.Row().Style(fullRow(0), s.Padding(0, 10, 0, 1)).Children(func() {
				tableRow(l, true, func() {
					for _, c := range []struct {
						label  string
						weight float32
					}{{"时间", 1.4}, {"场次", 1.5}, {"顺位", .8}, {"终局点数", 1.2}, {"段位分", .9}} {
						column(c.label, c.weight, gold)
					}
					ui.Box().Style(s.Width(28))
				})
			})
			scrollBody(0, func() {
				for _, game := range matches {
					tableRow(l, false, func() {
						date := time.Unix(int64(game.Ended), 0).Local().Format("01-02 15:04")
						room := game.Room
						if room == "" && game.Mode != 0 {
							room = fmt.Sprintf("#%d", game.Mode)
						}
						if room != "" {
							room += " · "
						}
						if game.Players == 4 {
							room += "四麻"
						} else {
							room += "三麻"
						}
						column(date, 1.4, cream)
						column(room, 1.5, cream)
						column(fmt.Sprintf("%d 位", game.Place), .8, placeInk[game.Place-1])
						column(formatCoins(int(game.Points)), 1.2, cream)
						tint := soft
						if game.Delta > 0 {
							tint = jade
						} else if game.Delta < 0 {
							tint = peach
						}
						column(gradingChange(game), .9, tint)
						d.copyMatch(game.UUID, copied)
					})
				}
			})
		})
	})
}

func (d *desk) copyMatch(uuid string, copied *ui.Signal[string]) {
	ui.ButtonBase().Label("复制牌谱 ID").Tooltip("复制牌谱 ID").Style(s.Width(28), s.Height(28), s.Radius(6),
		s.Hover(s.Background(rule)), s.Cursor(s.CursorPointer)).OnClick(func() {
		d.ctx.Clipboard().SetText(uuid)
		copied.Set(uuid)
	}).Children(func() {
		ui.Show(func() bool { return copied.Get() == uuid }, func() { glyph(tickIcon, 17, jade) }, func() { glyph(copyIcon, 16, gold) })
	})
}

func gradingChange(game match) string {
	if game.Delta == 0 {
		return "0"
	}
	if game.Level%10000/100 >= 6 {
		return fmt.Sprintf("%+.2f", float64(game.Delta)/100)
	}
	return fmt.Sprintf("%+d", game.Delta)
}

func distribution(l layout, counts [4]int, n int) {
	ui.Row().Style(fullRow(0), s.Height(l.height(24, 29)), s.NoShrink(true), s.Radius(14), s.Overflow(s.Clip),
		s.BorderColor(gold), s.BorderWidth(1)).Children(func() {
		for rank, count := range counts {
			if count == 0 {
				continue
			}
			pct := float64(count) * 100 / float64(n)
			text := fmt.Sprintf("%d 位  %.1f%%", rank+1, pct)
			full := fmt.Sprintf("%d 位   %d 场   %.1f%%", rank+1, count, pct)
			if pct < float64(l.width(23, 17, 12)) {
				text = fmt.Sprintf("%d 位", rank+1)
			}
			ui.Row().Tooltip(full).Style(flex(), s.Grow(float32(count)), s.Height(s.Fill), s.Background(placeBg[rank]),
				s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip)).Children(func() {
				ui.Text(text).Style(s.TextColor(cream), s.FontWeight(s.Bold), s.FontSize(l.width(11, 13, 15)), s.SingleLine(true))
			})
		}
	})
}

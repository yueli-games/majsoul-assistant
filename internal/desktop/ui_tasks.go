package desktop

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (d *desk) taskView(l layout, v taskInfo) {
	if len(v.Tasks) == 0 {
		emptyTool(taskIcon, "今日暂无任务", "服务端尚未返回每日任务。")
		return
	}
	completed := 0
	for _, t := range v.Tasks {
		if (t.Achieved || t.Rewarded) && !t.Failed {
			completed++
		}
	}
	scrollBody(l.height(8, 12), func() {
		ui.Row().Style(fullRow(l.width(8, 16, 20)), s.Padding(0, l.width(12, 18, 23)), s.Height(l.height(56, 74)), s.Radius(9), s.Overflow(s.Clip)).Draw(func(p *ui.Painter, r ui.Rect) {
			banner(1, r, p)
			p.FillGradient(r, ui.LinearGradient{Angle: 90, From: ink.Alpha(.8), To: ink.Alpha(.04)}, 8)
		}).Children(func() {
			ui.Text(fmt.Sprintf("已完成  %d / %d", completed, len(v.Tasks))).Style(heading(l.width(16, 19, 23)))
			ui.Box().Style(s.Width(1), s.Height(24), s.Background(gold.Alpha(.5)))
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Padding(4, 9), s.Background(ink.Alpha(.78)), s.Radius(16)).Children(func() {
				ui.Text(fmt.Sprintf("%d 项可领", v.Ready)).Style(s.FontSize(l.width(12, 14, 15)), s.TextColor(gold))
				d.gallery.icon(copperPicture, l.width(20, 23, 26))
				ui.Text(formatCoins(int(v.ReadyCoins))).Style(s.FontSize(l.width(15, 18, 21)), s.FontWeight(s.Bold), s.TextColor(gold))
			})
		})
		for _, t := range v.Tasks {
			d.taskCard(l, t)
		}
	})
}

func taskSymbol(goal string) int {
	switch {
	case strings.Contains(goal, "对局"):
		return 12
	case strings.Contains(goal, "前两位"):
		return 11
	case strings.Contains(goal, "未放铳"):
		return 14
	default:
		return 13
	}
}

func (d *desk) taskCard(l layout, t dailyTask) {
	status, accent, tone := "进行中", blue, s.Hex("#334575")
	switch {
	case t.Failed:
		status, accent, tone = "未完成", peach, s.Hex("#663344")
	case t.Rewarded:
		status, accent, tone = "已领取", soft, s.Hex("#42394c")
	case t.Achieved:
		status, accent, tone = "可领取", jade, s.Hex("#285856")
	}
	icon := l.height(l.width(42, 52, 58), l.width(48, 59, 68))
	size := l.width(14, 17, 20)
	gap := l.width(7, 12, 17)
	ui.Row().Style(fullRow(gap), s.Height(l.height(76, 93)), s.Padding(0, l.width(9, 14, 19)), s.NoShrink(true)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			border := outline(r, 1.5, 10)
			p.FillPathGradient(border, ui.LinearGradient{Angle: 90, From: tone, To: s.Hex("#282039")})
			p.StrokePath(border, 1.2, gold.Alpha(.68))
			p.StrokePath(outline(r, 4, 8), .8, gold.Alpha(.2))
		}).Children(func() {
		ui.Box().Style(s.Width(icon), s.Height(icon), s.Align(s.Center), s.Justify(s.Center), s.Background(ink.Alpha(.36)), s.BorderWidth(1), s.BorderColor(gold.Alpha(.62)), s.Radius(icon/2)).Children(func() {
			rewardIcon(taskSymbol(t.Goal), icon*.85)
		})
		ui.Column().Style(flex(), s.Gap(l.height(6, 9))).Children(func() {
			ui.Text(labeledItem(t.ID, t.Goal)).Style(heading(size), s.Width(s.Fill)).TooltipTruncated()
			ui.Row().Style(fullRow(8)).Children(func() {
				progress := fmt.Sprint(t.Count)
				if t.Target > 0 {
					progress += fmt.Sprintf(" / %d", t.Target)
					ui.Box().Style(flex(), s.Height(10), s.Padding(2), s.Background(ink.Alpha(.88)), s.Radius(5)).
						Children(func() {
							if t.Count > 0 {
								ui.Box().Style(s.Width(s.Percent(float32(min(t.Count, t.Target))*100/float32(t.Target))), s.Height(s.Fill), s.Radius(4)).Draw(func(p *ui.Painter, r ui.Rect) {
									p.FillGradient(r, ui.LinearGradient{Angle: 90, From: accent.Mix(tone, .48), To: accent}, 4)
								})
							}
						})
				}
				ui.Text(progress).Style(s.FontSize(l.width(12, 14, 15)), s.TextColor(accent), s.FontWeight(s.Bold))
			})
		})
		if t.Coins > 0 {
			ui.Column().Style(s.Width(l.width(46, 64, 82)), s.Align(s.Center), s.Gap(1)).Children(func() {
				d.gallery.icon(copperPicture, l.height(l.width(28, 32, 37), l.width(30, 37, 42)))
				ui.Text(formatCoins(int(t.Coins))).Style(s.FontSize(l.width(12, 14, 16)), s.TextColor(gold), s.FontWeight(s.Bold))
			})
		}
		ui.Box().Style(s.Width(1), s.Height(l.height(36, 46)), s.Background(rule))
		ui.Row().Style(s.Width(l.width(45, 72, 93)), s.Align(s.Center), s.Justify(s.Center), s.Gap(4)).Children(func() {
			if !l.narrow && t.Rewarded {
				glyph(tickIcon, 17, accent)
			}
			ui.Text(status).Style(heading(l.width(13, 16, 18)), s.TextColor(accent))
		})
	})
}

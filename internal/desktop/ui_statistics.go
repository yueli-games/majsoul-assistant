package desktop

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (d *desk) favorites(l layout, v favoritesInfo) {
	if len(v.Records) == 0 {
		emptyTool(chestIcon, "还没有收藏牌谱", "在游戏中收藏牌谱后，可在这里查找编号。")
		return
	}
	search := ui.NewSignal("")
	copied := ui.NewSignal("")
	ui.Row().Style(fullRow(9)).Children(func() {
		ui.TextInput(search).Placeholder("搜索牌谱 ID").Label("搜索牌谱 ID").Style(flex(), fieldStyle())
		ui.Text(fmt.Sprintf("已收藏 %d / %d", len(v.Records), v.Limit)).Style(s.TextColor(gold), s.FontSize(14))
	})
	ui.DynamicOn(search.Get, func(input string) {
		var matches []savedMatch
		q := strings.ToLower(strings.TrimSpace(input))
		for _, entry := range v.Records {
			if strings.Contains(strings.ToLower(entry.UUID), q) {
				matches = append(matches, entry)
			}
		}
		if len(matches) == 0 {
			emptyTool(scrollIcon, "没有匹配的收藏", "可以只输入牌谱 ID 的一部分。")
			return
		}
		ui.List(matches, func(entry savedMatch) string { return entry.UUID }, func(entry savedMatch, _ ui.ListRow) {
			ui.Row().Style(fullRow(10), s.Height(60), s.Padding(0, 11, 0, 4), s.BorderWidth(0, 0, 1, 0), s.BorderColor(rule)).Children(func() {
				sprite(scrollIcon, 32)
				ui.Column().Style(flex(), s.Gap(3)).Children(func() {
					dates := "开局 " + localDate(entry.Started)
					if entry.Ended != 0 && entry.Started != 0 {
						seconds := entry.Ended - entry.Started
						dates += fmt.Sprintf("   ·   %d 分 %02d 秒", seconds/60, seconds%60)
					}
					ui.Text(dates).Style(s.FontSize(l.width(12, 14, 15)), s.TextColor(gold))
					ui.Text(entry.UUID).Style(s.Width(s.Fill), s.SingleLine(true), s.FontSize(l.width(12, 13, 14))).TooltipTruncated()
				})
				d.copyMatch(entry.UUID, copied)
			})
		}).RowHeight(60).Label("收藏牌谱").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
	})
	paragraph("仅显示时间和编号，私人备注不会保留。")
}

func percentage(n, d uint64) string {
	if d == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(n)/float64(d))
}

func rankView(l layout, v rankStats) {
	period := ui.NewSignal(0)
	choices(period, "累计战绩", "月度战绩")
	ui.DynamicOn(period.Get, func(p int) {
		rows := v.Total
		if p == 1 {
			rows = v.Month
		}
		if len(rows) == 0 {
			emptyTool(tileIcon, "这一时段暂无段位场战绩", "战绩来自服务器汇总，与最近牌谱分开统计。")
			return
		}
		scrollBody(l.height(8, 11), func() {
			for _, row := range rows {
				name := map[uint64]string{1: "四麻东风", 2: "四麻半庄", 11: "三麻东风", 12: "三麻半庄"}[row.Mode]
				if name == "" {
					name = fmt.Sprintf("模式 %d", row.Mode)
				}
				var total, weighted uint64
				for i, count := range row.Places {
					total += count
					weighted += count * uint64(i+1)
				}
				avg, first := "—", "—"
				if total == row.Games && total > 0 {
					avg = fmt.Sprintf("%.2f", float64(weighted)/float64(total))
					first = percentage(row.Places[0], total)
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(7), s.Padding(10, 12), s.Radius(7), s.Background(cream.Alpha(.05))).Children(func() {
					ui.Row().Style(fullRow(8)).Children(func() {
						ui.Text(name).Style(heading(l.width(15, 17, 19)), s.TextColor(gold))
						ui.Text(fmt.Sprintf("%d 场", row.Games)).Style(s.FontSize(l.width(12, 14, 15)), s.TextColor(soft))
						ui.Box().Style(flex())
						ui.Text("平均顺位 " + avg).Style(s.FontSize(l.width(12, 14, 15)))
						ui.Text("一位率 "+first).Style(s.FontSize(l.width(12, 14, 15)), s.TextColor(jade))
					})
					ui.Row().Style(fullRow(6)).Children(func() {
						for _, cell := range []stat{
							{"总局数", fmt.Sprint(row.Rounds)}, {"立直率", percentage(row.Riichi, row.Rounds)},
							{"副露率", percentage(row.Calls, row.Rounds)}, {"最高连庄", fmt.Sprint(row.MaxRepeat)},
						} {
							ui.Column().Style(flex(), s.Align(s.Center), s.Gap(1)).Children(func() {
								ui.Text(cell.label).Style(s.FontSize(12), s.TextColor(soft))
								ui.Text(cell.value).Style(s.FontSize(l.width(14, 16, 17)))
							})
						}
					})
				})
			}
			paragraph("仅统计段位场。立直率和副露率按总局数计算。")
		})
	})
}

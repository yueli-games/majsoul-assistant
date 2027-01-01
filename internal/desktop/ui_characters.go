package desktop

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (d *desk) characterView(l layout, v characterInfo) {
	rows := v.Characters
	if len(rows) == 0 {
		emptyTool(characterIcon, "暂无雀士", "本次查询没有返回已拥有的雀士。")
		return
	}
	stats(l, stat{"拥有", fmt.Sprint(len(rows))}, stat{"契约", fmt.Sprint(v.Contracts)}, stat{"送礼", fmt.Sprintf("%d/%d", v.Sent, v.Limit)})
	visible := searchIndex(d.characterSearch, len(rows), func(i int) (uint64, string) {
		x := rows[i]
		return x.ID, x.Name + " " + x.Favorite + " " + x.CV
	}, nil)
	ui.Row().Style(fullRow(9), s.NoShrink(true)).Children(func() {
		searchBox(d.characterSearch, "搜索雀士、编号、喜好或配音", visible, len(rows))
	})
	cols := int(l.width(1, 2, 3))
	if l.large {
		cols = 4
	}
	gap := l.height(7, 11)
	h := l.height(125, 151)
	cardGrid("雀士名册", visible.Get, cols, h, gap, func(i int) {
		d.characterCard(l, rows[i], h)
	})
}

func (d *desk) characterCard(l layout, x character, h float32) {
	name := labeledItem(x.ID, x.Name)
	border, bg := rule, ink.Alpha(.76)
	if x.Main {
		border, bg = gold, s.Hex("#40273d")
	}
	font := l.width(13, 14, 15)
	ui.Column().Style(flex(), s.Height(h), s.Padding(l.height(7, 11), 12), s.Justify(s.SpaceBetween),
		s.Radius(10), s.BorderColor(border), s.BorderWidth(1), s.Background(bg)).
		Tooltip(fmt.Sprintf("%s   #%d", name, x.ID)).Children(func() {
		ui.Row().Style(fullRow(6)).Children(func() {
			ui.Text(name).Style(flex(), heading(l.width(16, 17, 19)), s.TextColor(cream)).TooltipTruncated()
			if x.Main {
				ui.Text("出战").Style(s.FontSize(12), s.Padding(2, 5), s.Radius(5), s.Background(plum.top), s.TextColor(gold))
			}
			state, tint := "未契约", soft
			if x.Contract {
				state, tint = "已契约", jade
			}
			ui.Text(state).Style(s.FontSize(font), s.TextColor(tint))
		})
		ui.Row().Style(fullRow(6)).Children(func() {
			rewardIcon(8, l.height(22, 26))
			ui.Text(fmt.Sprintf("羁绊 %d", x.Bond)).Style(heading(font+1), s.TextColor(peach))
			ui.Text(fmt.Sprintf("经验 %d", x.Experience)).Style(flex(), s.FontSize(font), s.TextColor(soft), s.SingleLine(true)).TooltipTruncated()
		})
		if family := profiles[x.ID].Favorite; family > 0 {
			ui.Row().Style(fullRow(6)).Children(func() {
				d.gallery.icon(303002+uint64(family)*10, l.height(24, 29))
				ui.Text("喜好").Style(s.FontSize(font), s.TextColor(gold))
				ui.Text(x.Favorite).Style(flex(), s.SingleLine(true), s.FontSize(font), s.TextColor(cream)).TooltipTruncated()
			})
		}
		ui.Row().Style(fullRow(6)).Children(func() {
			if x.CV != "" {
				ui.Text("配音 "+x.CV).Style(flex(), s.SingleLine(true), s.FontSize(13), s.TextColor(soft)).TooltipTruncated()
			}
			if x.Birthday != "" {
				ui.Text("生日 "+x.Birthday).Style(s.FontSize(13), s.TextColor(soft))
			}
		})
	})
}

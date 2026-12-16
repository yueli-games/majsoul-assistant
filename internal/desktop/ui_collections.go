package desktop

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func labeledItem(id uint64, name string) string {
	if name == "" {
		return fmt.Sprintf("编号 %d", id)
	}
	return name
}

func (d *desk) bagView(l layout, v bagInfo) {
	if len(v.Items) == 0 {
		emptyTool(bagIcon, "仓库中没有物品", "仅显示数量大于零的物品。")
		return
	}
	category := ui.NewSignal(0)
	q := ui.NewSignal("")
	categories := [...]uint64{0, 2, 1, 5, 7}
	visible := searchIndex(q, len(v.Items), func(i int) (uint64, string) { return v.Items[i].ID, v.Items[i].Name }, func(i int) bool {
		c := category.Get()
		return c == 0 || v.Items[i].Category == categories[c]
	})
	tabs := func() { choices(category, "全部", "礼物", "道具", "装饰", "称号") }
	if l.medium {
		tabs()
	}
	ui.Row().Style(fullRow(12), s.NoShrink(true)).Children(func() {
		if !l.medium {
			ui.Column().Style(flex()).Children(tabs)
		}
		searchBox(q, "搜索物品名称或编号", visible, len(v.Items))
	})
	cols := int(l.width(3, 4, 6))
	height := l.height(99, 114)
	if l.large {
		cols, height = 7, 144
	}
	cardGrid("仓库物品", visible.Get, cols, height, l.width(7, 10, 12), func(i int) {
		x := v.Items[i]
		itemFrame(x.ID, height, func() {
			d.itemArt(x.ID, l.height(59, l.width(66, 70, 73)))
			ui.Text("×"+formatCoins(int(x.Count))).Style(s.Position(s.Absolute), s.Right(4), s.Top(5), s.Radius(7), s.Padding(2, 5), s.TextColor(gold), s.FontSize(l.width(12, 13, 14)), s.FontWeight(s.Bold), s.Background(ink.Alpha(.87)))
			itemLabel(l, x.ID, x.Name)
		})
	})
}

func (d *desk) shopView(l layout, v shopInfo) {
	if len(v.Goods) == 0 {
		emptyTool(shopIcon, "货架暂无商品", "查询没有返回当前货架。")
		return
	}
	blueLeft, greenLeft := 0, 0
	for _, item := range v.stock {
		if item.Gift.Price == bluePrice {
			blueLeft += item.Left
		} else {
			greenLeft += item.Left
		}
	}
	stats(l, stat{"铜币", formatCoins(v.Balance)}, stat{"蓝礼物", fmt.Sprintf("%d 件", blueLeft)}, stat{"绿礼物", fmt.Sprintf("%d 件", greenLeft)})
	policy := d.settings.Get().gifts()
	plan, err := policy.plan(v.Balance, v.stock)
	msg := "余额不足以购买已勾选的礼物"
	switch {
	case !policy.enabled():
		msg = "可在设置中开启礼物购买"
	case err != nil:
		msg = err.Error()
	case plan.count() > 0:
		msg = fmt.Sprintf("%s  ·  花费 %s  ·  剩 %s", plan.summary(), formatCoins(v.Balance-plan.after), formatCoins(plan.after))
	}
	ui.Text("试算  ·  "+msg).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(l.width(13, 14, 15)), s.TextColor(soft))
	indices := make([]int, len(v.Goods))
	for i := range indices {
		indices[i] = i
	}
	cols := int(l.width(2, 4, 4))
	height := l.height(120, l.width(141, 139, 151))
	if l.large {
		height = 192
	}
	cardGrid("今日货架", func() []int { return indices }, cols, height, l.width(7, 9, 12), func(i int) {
		x := v.Goods[i]
		id := shopGoods[x.ID].Item
		itemFrame(id, height, func() {
			size := l.height(44, l.width(56, 53, 64))
			if l.large {
				size = 96
			}
			d.itemArt(id, size)
			itemLabel(l, id, x.Name)
			ui.Row().Style(fullRow(5), s.Justify(s.Center)).Children(func() {
				d.gallery.icon(copperPicture, l.width(16, 17, 19))
				ui.Text(formatCoins(x.Price)).Style(s.FontSize(l.width(14, 15, 17)), s.TextColor(gold), s.FontWeight(s.Bold))
			})
			ui.Row().Style(fullRow(5), s.Justify(s.Center)).Children(func() {
				label, color := fmt.Sprintf("剩余 %d", x.Remaining), soft
				if x.Remaining == 0 {
					label, color = "售罄", peach
				}
				ui.Text(label).Style(s.FontSize(12), s.TextColor(color))
				for _, order := range plan.orders {
					if order.Gift.ID == x.ID {
						ui.Text(fmt.Sprintf("试算 ×%d", order.count)).Style(s.FontSize(12), s.TextColor(gold), s.FontWeight(s.Bold))
					}
				}
			})
		})
	})
}

// A gift family has green, blue and purple variants in the item catalog.
// This only controls the illustration. Purchase eligibility comes from
// the checked shelf and explicit allowlist in gifts.go.
func giftKind(id uint64) int {
	if (id >= 303011 && id <= 303083 || id >= 303112 && id <= 303183) && id%10 >= 1 && id%10 <= 3 && items[id].Category == 2 {
		return int(id / 10 % 10)
	}
	return 0
}

func (d *desk) itemArt(id uint64, size float32) {
	switch items[id].Category {
	case 5:
		sprite(tileIcon, size)
	case 7:
		sprite(trophyIcon, size)
	case 8:
		rewardIcon(2, size)
	case 6:
		sprite(chestIcon, size)
	default:
		d.gallery.icon(id, size)
	}
}

func itemFrame(id uint64, height float32, body func()) {
	tint := gold
	if giftKind(id) > 0 {
		tint = [...]s.Color{gold, jade, blue, s.Hex("#e5afff")}[id%10]
	}
	hint := fmt.Sprintf("%s   #%d", galleryItemName(id), id)
	ui.Column().Style(flex(), s.Height(height), s.Gap(3), s.Padding(4, 6), s.Align(s.Center), s.Justify(s.Center), s.Radius(10)).Tooltip(hint).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillRadialGradient(r, ui.RadialGradient{Center: ui.Point{X: .5, Y: .3}, Stops: []ui.GradientStop{
				{At: 0, Color: ink.Mix(tint, .4)}, {At: .7, Color: ink.Mix(tint, .11)}, {At: 1, Color: ink},
			}}, 9)
			p.StrokePath(outline(r, 1, 7), 1.25, tint.Alpha(.74))
			p.StrokePath(outline(r, 4, 6), .75, tint.Alpha(.22))
		}).Children(body)
}

func itemLabel(l layout, id uint64, name string) {
	ui.Text(labeledItem(id, name)).Style(s.Width(s.Fill), s.TextAlign(s.Center), heading(l.width(14, 15, 16)), s.TextColor(cream)).TooltipTruncated()
}

func achievementView(l layout, v achievementInfo) {
	if len(v.Completed) == 0 {
		emptyTool(trophyIcon, "暂无已解锁成就", "这里只显示已达成的成就。")
		return
	}
	list := v.Completed
	q := ui.NewSignal("")
	visible := searchIndex(q, len(list), func(i int) (uint64, string) { return list[i].ID, list[i].Name }, nil)
	ui.Row().Style(fullRow(9), s.NoShrink(true)).Children(func() { searchBox(q, "搜索成就名称或编号", visible, len(list)) })
	height := l.height(61, 74)
	cols := int(l.width(1, 1, 2))
	cardGrid("已达成成就", visible.Get, cols, height, l.height(7, 10), func(i int) {
		x := list[i]
		ui.Row().Style(flex(), s.Height(height), s.Align(s.Center), s.Gap(10), s.Padding(0, 13), s.BorderColor(rule), s.BorderWidth(1), s.Radius(9)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				p.FillGradient(r, ui.LinearGradient{Angle: 90, From: s.Hex("#553344"), To: ink.Alpha(.78)}, 9)
			}).Children(func() {
			sprite(trophyIcon, l.height(39, 49))
			ui.Column().Style(flex(), s.Gap(5)).Children(func() {
				ui.Text(labeledItem(x.ID, x.Name)).Style(s.Width(s.Fill), heading(l.width(15, 17, 18)), s.TextColor(gold)).TooltipTruncated()
				ui.Row().Style(fullRow(10)).Children(func() {
					ui.Text(fmt.Sprintf("#%d", x.ID)).Style(s.FontSize(12), s.TextColor(soft))
					ui.Text(localDate(x.Achieved)).Style(flex(), s.SingleLine(true), s.FontSize(12), s.TextColor(soft)).TooltipTruncated()
				})
			})
			glyph(tickIcon, 21, jade)
		})
	})
}

package desktop

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type toolSection struct {
	title, short string
	keys         [3]toolKey
}

var sections = [...]toolSection{
	{"对局记录", "对局", [3]toolKey{keyRecords, keyStats, keyFavorites}},
	{"每日奖励", "日常", [3]toolKey{keyTasks, keyRevive, keyMonth}},
	{"物品与邮件", "物品", [3]toolKey{keyBag, keyShop, keyMail}},
	{"雀士与友人", "雀舍", [3]toolKey{keyCharacters, keyAchievements, keyFriends}},
}

func groupIndex(k toolKey) int {
	for i, section := range sections {
		for _, key := range section.keys {
			if key == k {
				return i
			}
		}
	}
	panic("tool missing from directory")
}

var toolTitles = map[toolKey]string{
	keyStats: "段位战绩", keyFavorites: "收藏牌谱",
	keyRecords: "最近牌谱", keyTasks: "每日任务", keyBag: "我的仓库", keyShop: "杂货屋", keyCharacters: "我的雀士",
	keyAchievements: "已获成就", keyMail: "邮件附件", keyFriends: "友人状态", keyRevive: "复活币", keyMonth: "月卡辉玉",
}

func toolByKey(key toolKey) toolSpec {
	for _, v := range toolCatalog {
		if v.Key == key {
			return v
		}
	}
	panic("unregistered desktop tool")
}

func (d *desk) tools(l layout) {
	ui.DynamicOn(d.selected.Get, func(key toolKey) {
		ui.Row().Style(fullRow(l.width(7, 12, 20)), s.Grow(1), s.MinHeight(0), s.Align(s.Start), s.Justify(s.Center)).Children(func() {
			if key != "" {
				d.sidebar(l, key)
			}
			ui.Column().Style(flex(), s.MaxWidth(1140), s.Height(s.Fill), s.Gap(l.height(7, 12)),
				s.Padding(l.height(15, 21), l.width(15, 22, 31), l.height(13, 19))).Draw(frame(panel)).Children(func() {
				d.toolHeader(l, key)
				divider()
				if key == "" {
					d.directory(l)
				} else {
					d.toolContent(l, key)
				}
				divider()
				ui.Row().Style(fullRow(6), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
					if !l.narrow {
						sprite(bellIcon, 20)
					}
					hint := "切页优先使用缓存，联网查询请避开对局"
					if key == keyTasks {
						hint = "查询可能使游戏下线，任务奖励请在游戏内领取"
					}
					ui.Text(hint).Style(s.TextColor(gold), s.FontSize(l.width(12, 13, 14)))
				})
			})
		})
	})
}

// A single accordion keeps the four destinations visible with three related
// tools under the open section. Browsing the sections never initiates a login.
func (d *desk) sidebar(l layout, key toolKey) {
	width := l.width(77, 119, 153)
	if l.large {
		width = 176
	}
	ui.Column().Style(s.Width(width), s.Height(s.Fill), s.Padding(2, 0), s.Gap(l.height(5, 8)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.DynamicOn(d.group.Get, func(open int) {
			for i, section := range sections {
				label := section.title
				if l.narrow {
					label = section.short
				} else if l.medium {
					label = strings.ReplaceAll(label, "与", "")
				}
				bg := dark
				if open == i {
					bg = azure
				}
				ui.ButtonBase().Label(section.title).Tooltip(section.title).Style(fullRow(4), s.Height(l.height(42, 53)), s.Justify(s.Center), s.Padding(0, l.width(9, 12, 15)), s.Cursor(s.CursorPointer)).
					OnClick(func() { d.group.Set(i) }).Draw(frame(bg)).Children(func() {
					ui.Text(label).Style(heading(l.width(15, 16, 19)), s.TextColor(gold))
					ui.Box().Style(flex())
					arrow := expandIcon
					if i == open {
						arrow = collapseIcon
					}
					glyph(arrow, 14, gold)
				})
				if i != open {
					continue
				}
				for _, k := range section.keys {
					color, bg := cream, ink.Alpha(.87)
					if k == key {
						color, bg = gold, s.Hex("#763552")
					}
					label := toolByKey(k).Title
					ui.ButtonBase().Label(label).Tooltip(toolByKey(k).Detail).
						Style(fullRow(l.width(3, 6, 8)), s.Justify(s.Center), s.Height(l.height(39, 47)), s.Radius(7), s.Background(bg),
							s.BorderWidth(1), s.BorderColor(color.Alpha(.58)), s.Hover(s.Background(plum.top)), s.Cursor(s.CursorPointer)).
						OnClick(func() { d.openTool(k) }).Children(func() {
						if !l.narrow {
							sprite(toolIcons[k], l.width(20, 26, 31))
						}
						ui.Text(label).Style(heading(l.width(14, 15, 17)), s.TextColor(color))
						d.readDot(k)
					})
				}
			}
		})
		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			if r.H < 38 {
				return
			}
			h := min(r.H, r.W*.76)
			p.Image(mascot(), ui.Rect{X: r.X - 5, Y: r.Y + r.H - h, W: 2 * h, H: h}, ui.Contain)
		}).IgnoreInput(true)
	})
}

func (d *desk) readDot(key toolKey) {
	ui.Dynamic(func() {
		var color s.Color
		switch {
		case d.loading[key].Get():
			color = gold
		case d.results[key].Get() == nil:
			return
		case d.results[key].Get().Error != "":
			color = peach
		default:
			color = jade
		}
		ui.Box().Style(s.Position(s.Absolute), s.Top(6), s.Right(7), s.Width(6), s.Height(6), s.Radius(3), s.Background(color))
	})
}

func (d *desk) toolHeader(l layout, key toolKey) {
	title, icon := "全部工具", bookIcon
	if key != "" {
		title, icon = toolTitles[key], toolIcons[key]
	}
	checkedAt := func() string {
		result := d.results[key].Get()
		if result == nil {
			return ""
		}
		tip := result.Checked.Local().Format("2006-01-02 15:04:05")
		if result.Error == "" {
			tip += fmt.Sprintf("\n本页最多缓存 %.0f 分钟，点「刷新」可立即查询", toolByKey(key).freshFor.Minutes())
		}
		if ticket, ok := result.Data.(ticketInfo); ok && ticket.ServerTime != 0 {
			tip += "\n服务器时间（本地时区） " + localDate(ticket.ServerTime)
		}
		return tip
	}
	ui.Row().Style(fullRow(l.width(4, 8, 13)), s.NoShrink(true)).Children(func() {
		if !l.narrow {
			sprite(icon, l.height(40, l.width(42, 46, 56)))
		}
		ui.Text(title).Style(heading(l.width(19, 23, 29)))
		if key != "" && !l.narrow {
			ui.Box().Style(s.Width(1), s.Height(23), s.Background(gold.Alpha(.6)))
			ui.Text(func() string {
				if d.loading[key].Get() {
					return "正在查询…"
				}
				if v := d.results[key].Get(); v != nil {
					if v.Error != "" {
						return "查询失败"
					}
					return "更新于 " + v.Checked.Local().Format("15:04")
				}
				return "待查询"
			}).Style(s.FontSize(l.width(12, 12, 14)), s.TextColor(gold), s.SingleLine(true)).Tooltip(checkedAt)
		}
		ui.Box().Style(flex())
		if key == "" {
			button("离线图鉴", azure, l.height(33, 39), l.width(13, 15, 17), func() { d.open(galleryPage) })
		}
		if key == keyCharacters || key == keyBag || key == keyShop || key == keyTasks {
			ui.Show(func() bool { return !d.gallery.ready.Get() }, func() {
				button("图鉴缓存", azure, 33, 14, func() { d.open(helpPage) }, s.Padding(0, 9))
			})
		}
		ui.Show(d.connected, func() {
			ui.Show(func() bool { return d.busy.Get() == "查询中" }, func() {
				ui.Show(func() bool { return d.progress.Get().total > 1 }, func() {
					ui.Text(func() string {
						p := d.progress.Get()
						return fmt.Sprintf("已完成 %d / %d", p.done, p.total)
					}).Style(s.FontSize(l.width(12, 14, 15)), s.TextColor(gold))
				})
				button("取消查询", plum, 36, 15, d.cancelQuery)
			}, func() {
				font := l.width(13, 15, 17)
				if key != "" {
					iconButton("刷新", refreshIcon, sun, l.height(33, 39), font, func() { d.query(string(key)) }).Disabled(d.working)
				} else {
					iconButton("刷新全部", refreshIcon, sun, l.height(33, 39), font, func() { d.query("all") }).Disabled(d.working)
				}
			})
		}, func() {
			button("登录授权", sun, 35, 15, func() { d.open(homePage) })
		})
	})
	if key != "" && l.narrow {
		ui.Show(func() bool { return d.results[key].Get() != nil && !d.loading[key].Get() }, func() {
			ui.Text(func() string {
				v := d.results[key].Get()
				if v == nil {
					return ""
				}
				return "查询时间  " + v.Checked.Local().Format("01-02 15:04")
			}).Style(s.FontSize(12), s.TextColor(soft)).Tooltip(checkedAt)
		})
	}
}

func banner(index int, r ui.Rect, p *ui.Painter) {
	const strip = 313.5
	// Crop the central band to fit, retaining the blank space on the left.
	w, h := float32(1254), float32(strip-4)
	if r.W <= 0 || r.H <= 0 {
		return
	}
	if r.W/r.H > w/h {
		h = w * r.H / r.W
	} else {
		w = h * r.W / r.H
	}
	offset := (strip - h) * .5
	if index == 1 {
		offset *= .78
	}
	p.ImageRegion(scenes(), ui.Rect{X: (1254 - w) * .59, Y: strip*float32(index) + offset, W: w, H: h}, r)
}

func (d *desk) directory(l layout) {
	cols := 2
	if l.narrow {
		cols = 1
	}
	gap := l.height(10, 17)
	// Each chapter is one illustration and three direct destinations.
	scrollBody(gap, func() {
		for start := 0; start < len(sections); start += cols {
			ui.Row().Style(fullRow(gap)).Children(func() {
				for i := start; i < start+cols; i++ {
					d.directorySection(l, i)
				}
			})
		}
	})
}

func (d *desk) directorySection(l layout, i int) {
	section := sections[i]
	h := l.height(64, l.width(81, 79, 96))
	icon := l.height(36, l.width(44, 44, 49))
	if l.large {
		h = 121
		icon = 63
	}
	ui.Column().Style(flex(), s.Padding(1), s.Radius(11), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(gold.Alpha(.68)), s.Background(ink.Alpha(.88))).Children(func() {
		ui.Row().Style(fullRow(4), s.Height(h), s.Padding(0, 18), s.Radius(9), s.Overflow(s.Clip)).Draw(func(p *ui.Painter, r ui.Rect) { banner(i, r, p) }).Children(func() {
			ui.Text(section.title).Style(heading(l.height(19, l.width(21, 21, 25))), s.TextColor(cream))
		})
		ui.Row().Style(fullRow(2), s.Padding(l.height(4, 7), 5)).Children(func() {
			for n, k := range section.keys {
				if n != 0 {
					ui.Box().Style(s.Width(1), s.Height(icon*.84), s.Background(rule))
				}
				spec := toolByKey(k)
				ui.ButtonBase().Label(spec.Title).Tooltip(spec.Detail).OnClick(func() { d.openTool(k) }).
					Style(flex(), s.Direction(s.Vertical), s.Height(icon+l.height(26, 32)), s.Radius(7), s.Gap(2),
						s.Cursor(s.CursorPointer), s.Hover(s.Background(plum.top.Alpha(.52)))).Children(func() {
					sprite(toolIcons[k], icon)
					ui.Text(spec.Title).Style(heading(l.height(14, 17)), s.TextColor(cream))
					d.readDot(k)
				})
			}
		})
	})
}

func (d *desk) toolContent(l layout, key toolKey) {
	spec := toolByKey(key)
	ui.Dynamic(func() {
		r := d.results[key].Get()
		switch {
		case (r == nil || r.Error != "") && d.loading[key].Get():
			emptyTool(toolIcons[key], "正在查询"+spec.Title, "正在读取账户信息，可切换工具或取消查询。")
		case r == nil:
			hint := "等待刷新，点击「刷新」可立即读取。"
			if !d.connected.Get() {
				hint = "返回首页验证账户后即可查询。"
			}
			emptyTool(toolIcons[key], spec.Detail, hint)
		case r.Error != "":
			emptyTool(bellIcon, "未能读取"+spec.Title, r.Error)
		default:
			d.dataView(l, r)
		}
	})
}

func emptyTool(icon int, title, hint string) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(8), s.Align(s.Center), s.Justify(s.Center), s.Gap(13)).Children(func() {
		sprite(icon, 86)
		ui.Text(title).Style(s.Font(displayFace), s.FontSize(19), s.FontWeight(s.Bold), s.TextAlign(s.Center), s.TextColor(gold))
		ui.Text(hint).Style(s.FontSize(14), s.TextAlign(s.Center), s.TextColor(soft), s.MaxLines(4)).TooltipTruncated()
	})
}

func (d *desk) dataView(l layout, r *queryResult) {
	switch data := r.Data.(type) {
	case recordsInfo:
		d.records(l, data)
	case rankStats:
		rankView(l, data)
	case favoritesInfo:
		d.favorites(l, data)
	case bagInfo:
		d.bagView(l, data)
	case taskInfo:
		d.taskView(l, data)
	case shopInfo:
		d.shopView(l, data)
	case characterInfo:
		d.characterView(l, data)
	case achievementInfo:
		achievementView(l, data)
	case mailSummary:
		mailView(l, data)
	case friendsInfo:
		friendView(l, data)
	case coinInfo:
		d.coinView(l, data)
	case ticketInfo:
		d.ticketView(l, data)
	}
}

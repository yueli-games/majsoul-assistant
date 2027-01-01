package desktop

import (
	"errors"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type scheduleForm struct {
	mode                       *ui.Signal[int]
	start, end                 *ui.Signal[string]
	buy, catchUp, ticket, mail *ui.Signal[bool]
	saved                      *ui.Signal[Settings]
	message                    *ui.Signal[string]
}

func scheduleMode(v Settings) int {
	if v.Mode == "random" {
		return 1
	}
	return 0
}

func newScheduleForm(v Settings) scheduleForm {
	return scheduleForm{mode: ui.NewSignal(scheduleMode(v)), start: ui.NewSignal(v.Start), end: ui.NewSignal(v.End),
		buy: ui.NewSignal(v.AutoBuyGifts), catchUp: ui.NewSignal(v.CatchUp), ticket: ui.NewSignal(v.MonthTicket), mail: ui.NewSignal(v.MailAttachments),
		saved: ui.NewSignal(v), message: ui.NewSignal("")}
}

// Keep bound inputs in sync with local changes without replacing an edit.
func (f scheduleForm) sync(v Settings) {
	if f.saved.Peek() == v || f.dirty() {
		return
	}
	f.load(v)
}

func (f scheduleForm) load(v Settings) {
	f.show(v)
	f.saved.Set(v)
	f.message.Set("")
}

func (f scheduleForm) show(v Settings) {
	f.mode.Set(scheduleMode(v))
	f.start.Set(v.Start)
	f.end.Set(v.End)
	f.buy.Set(v.AutoBuyGifts)
	f.catchUp.Set(v.CatchUp)
	f.ticket.Set(v.MonthTicket)
	f.mail.Set(v.MailAttachments)
}

func (f scheduleForm) value() Settings {
	mode := "fixed"
	if f.mode.Get() == 1 {
		mode = "random"
	}
	return Settings{Mode: mode, Start: f.start.Get(), End: f.end.Get(), AutoBuyGifts: f.buy.Get(), CatchUp: f.catchUp.Get(), MonthTicket: f.ticket.Get(), MailAttachments: f.mail.Get()}
}
func (f scheduleForm) dirty() bool {
	a, b := f.value(), f.saved.Get()
	return a.Mode != b.Mode || a.Start != b.Start || (a.Mode == "random" && a.End != b.End) ||
		a.AutoBuyGifts != b.AutoBuyGifts || a.CatchUp != b.CatchUp || a.MonthTicket != b.MonthTicket || a.MailAttachments != b.MailAttachments
}

func (d *desk) saveSettings() {
	if d.working() || !d.form.dirty() {
		return
	}
	base, v := d.form.saved.Peek(), d.form.value()
	d.work("正在保存", func() (func(), error) {
		saved, err := d.m.save(base, v)
		return func() {
			if err != nil {
				if errors.Is(err, errSettingsConflict) {
					d.form.load(saved)
				}
				d.form.message.Set("未保存：" + err.Error())
				return
			}
			// Preserve edits made while the save was in flight, rebased on the committed switches.
			current := d.form.value()
			d.form.load(saved)
			d.form.show(applyEdits(v, current, saved))
			d.form.message.Set("已保存")
		}, nil
	})
}

func (d *desk) nightPage(l layout, p page) {
	margin := l.width(10, 17, 27)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(l.height(6, 10), margin, l.height(10, 23))).Children(func() {
		ui.Row().Style(fullRow(l.width(7, 11, 16)), s.NoShrink(true), s.Padding(0, 0, l.height(5, 9), 0)).Children(func() {
			h := l.height(34, 40)
			ui.Show(func() bool { return p == toolsPage && d.selected.Get() != "" }, func() {
				ui.ButtonBase().Label("全部工具").Tooltip("返回全部工具").Style(s.Width(h), s.Height(h), s.Cursor(s.CursorPointer)).
					Draw(frame(dark)).OnClick(func() { d.openTool("") }).Children(func() { glyph(backIcon, 21, gold) })
			})
			ui.Show(func() bool {
				return p == historyPage || (p == settingsPage || p == helpPage) && d.back.Get() != homePage
			}, func() {
				ui.ButtonBase().Label("返回").Tooltip("返回上一页").Style(s.Width(h), s.Height(h)).
					Draw(frame(dark)).OnClick(d.returnToParent).Children(func() { glyph(backIcon, 21, gold) })
			})
			iconButton("首页", homeIcon, dark, h, l.width(15, 17, 18), func() { d.open(homePage) })
			ui.Box().Style(s.Width(1), s.Height(h*.72), s.Background(gold.Alpha(.7)))
			logo(l.height(128, l.width(130, 158, 188)))
			ui.Box().Style(flex())
			d.pageButtons(l, false)
		})
		if p == toolsPage {
			d.tools(l)
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Justify(s.Center)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(812), s.Height(s.Fill), s.Padding(l.height(15, 23), l.width(21, 32, 38), l.height(14, 24)),
				s.Gap(l.height(7, 13))).Draw(frame(panel)).Children(func() {
				title, icon := "执行设置", gearIcon
				if p == helpPage {
					title, icon = "使用帮助", bookIcon
				}
				if p == historyPage {
					title, icon = "运行记录", dateIcon
				}
				ui.Row().Style(fullRow(10)).Children(func() {
					sprite(icon, l.height(31, 43))
					ui.Text(title).Style(heading(l.height(21, 28)))
					ui.Box().Style(flex())
					if p == settingsPage {
						ui.Text(func() string {
							if d.settings.Get().Enabled {
								return "自动领取已启用"
							}
							if d.settings.Get().CleanupPending {
								return "系统任务待清理"
							}
							return "在首页启用定时"
						}).Style(s.FontSize(13), s.TextColor(gold))
						d.historyButton(l)
					}
					if p == helpPage {
						d.networkButton(34)
					}
					if p == historyPage {
						ui.Text("本机最近 25 次").Style(s.TextColor(gold), s.FontSize(13))
					}
				})
				divider()
				switch p {
				case settingsPage:
					d.preferences(l)
				case helpPage:
					d.help(l)
				case historyPage:
					d.runHistory()
				}
			})
		})
	})
}

func scrollBody(gap float32, body func()) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(2, 10, 4, 1), s.Gap(gap)).Children(body)
	})
}

func subheading(title string) {
	ui.Text(title).Style(heading(18), s.TextColor(gold))
}

func paragraph(value string) {
	ui.Text(value).Style(s.Width(s.Fill), s.FontSize(14), s.LineHeight(1.45), s.TextColor(soft))
}

func choices(selected *ui.Signal[int], labels ...string) {
	ui.Row().Style(fullRow(3), s.NoShrink(true), s.Padding(2), s.Background(ink.Alpha(.7)),
		s.BorderColor(bronze), s.BorderWidth(1), s.Radius(9)).Children(func() {
		for i, label := range labels {
			ui.Show(func() bool { return selected.Get() == i }, func() {
				button(label, sun, 32, 15, func() { selected.Set(i) }, flex(), s.Padding(0, 6))
			}, func() {
				ui.ButtonBase().Label(label).Style(flex(), s.Height(32), s.Radius(6), s.Hover(s.Background(gold.Alpha(.1))),
					s.Cursor(s.CursorPointer)).OnClick(func() { selected.Set(i) }).Children(func() {
					ui.Text(label).Style(heading(15), s.TextColor(cream))
				})
			})
		}
	})
}

func (d *desk) preferences(l layout) {
	f := d.form
	gap := l.height(7, 15)
	if d.ctx.Size().Peek().Height < 700 {
		gap = min(gap, 8)
	}
	scrollBody(gap, func() {
		subheading("领取时间")
		choices(f.mode, "固定时间", "随机时段")
		ui.Row().Style(fullRow(10)).Children(func() {
			ui.Text(func() string {
				if f.mode.Get() == 1 {
					return "开始"
				}
				return "每天"
			}).Style(s.TextColor(soft))
			ui.TextInput(f.start).Placeholder("10:00").Label("开始时间").Style(fieldStyle(), s.Width(100))
			ui.Show(func() bool { return f.mode.Get() == 1 }, func() {
				ui.Text("结束").Style(s.TextColor(soft))
				ui.TextInput(f.end).Placeholder("12:00").Label("结束时间").Style(fieldStyle(), s.Width(100))
			})
			if !l.narrow {
				ui.Box().Style(flex())
				ui.Text("本机时间 · 24 小时制").Style(s.FontSize(13), s.TextColor(soft))
			}
		})
		ui.Checkbox(f.catchUp, "错过后当天补领").Style(s.FontSize(15))
		divider()
		subheading("领取内容")
		ui.Row().Style(fullRow(l.width(18, 32, 40)), s.NoShrink(true)).Children(func() {
			ui.Checkbox(f.ticket, "顺便领月卡辉玉").Style(s.FontSize(15))
			ui.Checkbox(f.mail, "自动领取邮件附件").Style(s.FontSize(15))
		})
		paragraph("没有月卡会跳过，不会续费。先处理复活币，再领附件，保留邮件。")
		ui.Row().Style(fullRow(8), s.NoShrink(true)).Children(func() {
			ui.Checkbox(f.buy, "自动购买礼物").Style(s.FontSize(15))
			ui.Box().Style(flex())
			ui.Text("每日上限 "+formatCoins(giftDailyLimit)+" 铜币").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(gold))
		})
		paragraph("先蓝后绿，同款买完再换。手动与定时共用额度，无法领币就不买。")
	})
	divider()
	ui.Row().Style(fullRow(8), s.NoShrink(true)).Children(func() {
		d.updateButton()
		d.networkButton(38)
		ui.Text(func() string {
			if d.busy.Get() == "正在保存" {
				return "正在保存…"
			}
			if strings.HasPrefix(f.message.Get(), "未保存：") {
				return f.message.Get()
			}
			if f.dirty() {
				return "有未保存的修改"
			}
			return f.message.Get()
		}).Style(flex(), s.FontSize(13), s.TextColor(gold), s.MaxLines(2)).TooltipTruncated()
		iconButton("保存设置", tickIcon, sun, 38, 16, d.saveSettings).Disabled(func() bool { return d.working() || !f.dirty() })
	})
}

func (d *desk) help(l layout) {
	open := func(label, url string) { button(label, dark, 34, 14, func() { d.ctx.OpenURL(url) }) }
	scrollBody(l.height(9, 13), func() {
		ui.Text("账户风险").Style(heading(18), s.TextColor(peach))
		paragraph("保存账户后，启动助手会登录雀魂。刷新、立即执行和定时领取也可能使其他设备下线，请先结束对局。自动操作可能导致账户受限，登录异常时请先停用定时。")
		open("查看雀魂服务协议", "https://www.maj-soul.com/#/service_bar")
		divider()
		d.galleryControls(l)
		divider()
		subheading("工具查询")
		paragraph("每页缓存 1～5 分钟，过期后再进入会自动查询。点「刷新」重查本页，点「刷新全部」同步账户、铜币、定时状态和所有工具。查询可取消，不会购买或领奖。")
		subheading("立即执行与定时")
		paragraph("点首页「立即执行」按已保存的设置领取一次，无需启用定时。启用定时后，关闭窗口也能执行，电脑需开机、登录系统并联网。在设置的「运行记录」里查看结果。")
		subheading("邮件附件")
		paragraph("勾选「自动领取邮件附件」并保存后，手动和定时执行都会优先领取快到期的附件。打开邮件页或刷新只会查询。若领取未确认，请到游戏邮箱核对，助手不会重复发送这封邮件的领取请求。")
		subheading("领币与礼物")
		paragraph("最高段位为雀豪、今天未领且余额低于 18,000 铜币时可领。开启自动购买礼物后，领取前会尽量买满，先买蓝色（75,000 铜币），再买绿色（15,000 铜币）。库存或额度不足以领币时，整单不买。")
		paragraph("本机每个账户手动和定时合计每天最多花 " + formatCoins(giftDailyLimit) + " 铜币，北京时间 05:00 重置。购买结果未确认时，当天暂停买礼物，请到游戏内核对。")
		divider()
		subheading("关于")
		paragraph("雀魂助手由月离开发，是非官方工具。")
		ui.Row().Style(fullRow(8)).Children(func() {
			open("GitHub", "https://github.com/yueli-games/majsoul-assistant")
			open("月离万事屋", "https://www.yuelili.com/")
			open("B站", "https://space.bilibili.com/4279370")
		})
	})
}

var historyIcon = lineIcon("M3 4V10H9 M3 10A9 9 0 1 1 5 18 M12 7V12L15 14")

func (d *desk) historyButton(l layout) {
	ui.DynamicOn(func() bool {
		entry := d.latest.Get()
		return entry.Text != "" && !entry.OK
	}, func(failed bool) {
		tone, icon := dark, historyIcon
		if failed {
			tone, icon = plum, warningIcon
		}
		detail := func() string {
			entry := d.latest.Get()
			if entry.Text == "" {
				return "查看本机手动和定时运行记录"
			}
			return entry.Time + "  " + entry.Text
		}
		iconButton("运行记录", icon, tone, l.height(31, 35), l.width(13, 14, 15), func() { d.open(historyPage) }, s.Padding(0, 11), s.NoShrink(true)).
			Description(detail).Tooltip(detail)
	})
}

func (d *desk) runHistory() {
	ui.DynamicOn(d.latest.Get, func(Entry) {
		log, err := scheduledEntries(d.m)
		scrollBody(12, func() {
			if err != nil {
				paragraph(errHistoryRead.Error())
				return
			}
			if len(log) == 0 {
				paragraph("手动或定时执行后，可在此查看结果。")
				return
			}
			for _, v := range log {
				tint := jade
				if !v.OK {
					tint = peach
				}
				ui.Row().Style(fullRow(12), s.Align(s.Start)).Children(func() {
					ui.Text(v.Time).Style(s.TextColor(tint), s.FontSize(13), s.NoShrink(true))
					ui.Text(v.Text).Style(flex(), s.FontSize(14)).Selectable()
				})
				divider()
			}
		})
	})
}

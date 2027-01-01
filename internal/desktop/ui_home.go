package desktop

import (
	"errors"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (d *desk) home(l layout) {
	edge := l.width(9, 20, 28)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(l.height(6, 10), edge, l.height(9, 20), edge)).Children(func() {
		ui.Row().Style(fullRow(l.width(5, 10, 18)), s.NoShrink(true), s.Height(l.height(57, 77))).Children(func() {
			ui.Show(d.connected, func() {
				d.playerCard(l)
				if l.narrow {
					ui.Box().Style(s.Grow(1))
				} else {
					// Let the logo scale with the space left between rank and balance.
					ui.Box().Style(flex(), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Box().Style(s.Width(s.Fill), s.MaxWidth(l.height(141, l.width(0, 146, 197))), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
							if r.W >= 90 {
								p.Image(titleArt(), r, ui.Contain)
							}
						}).IgnoreInput(true)
					})
				}
				d.copperBalance(l)
				ui.Show(func() bool { return !d.editing.Get() }, func() { d.mailGift(l) })
			}, func() {
				logo(l.height(l.width(110, 145, 164), l.width(110, 163, 214)))
				ui.Box().Style(flex())
			})
			d.pageButtons(l, true)
		})
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center)).Children(func() {
			ui.Box().Style(flex())
			ui.Column().Style(s.Width(s.Percent(l.width(64, 59, 55))), s.MaxWidth(806), s.Height(s.Fill), s.MaxHeight(844), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Show(d.editing, func() {
					d.loginPanel(l)
				}, func() {
					d.homeStatus(l)
				})
				d.dock(l)
			})
		})
	})
}

func levelLabel(v Level) string {
	if v.ID == 0 {
		return "—"
	}
	if name := levelNames[v.ID]; name != "" {
		if v.Stale {
			return name + "（上次）"
		}
		return name
	}
	return fmt.Sprint(v.ID)
}

func (d *desk) pageButtons(l layout, home bool) {
	for _, item := range []struct {
		label string
		page  page
	}{{"帮助", helpPage}, {"设置", settingsPage}} {
		size := l.width(34, 39, 44)
		width := size
		if !home && !l.narrow {
			width += 55
		}
		ui.ButtonBase().Label(item.label).Tooltip(item.label).Style(s.Height(size), s.Width(width), s.Gap(4), s.Cursor(s.CursorPointer)).
			Draw(frame(dark)).OnClick(func() { d.open(item.page) }).Children(func() {
			if item.page == helpPage {
				glyph(helpIcon, size*.62, gold)
			} else {
				sprite(gearIcon, size*.76)
				ui.Show(d.hasUpdate, func() {
					ui.Box().Style(s.Position(s.Absolute), s.Top(1), s.Right(1), s.Width(10), s.Height(10), s.Radius(5), s.Background(jade), s.BorderWidth(1), s.BorderColor(ink)).IgnoreInput(true)
				})
			}
			if !home && !l.narrow {
				ui.Text(item.label).Style(heading(17))
			}
		})
	}
}

func (d *desk) loginPanel(l layout) {
	space := l.height(6, 11)
	ui.Box().Style(s.Grow(1))
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(475), s.Padding(l.height(17, 27), l.width(20, 27, 35)),
		s.NoShrink(true), s.Gap(space)).Draw(frame(panel)).Children(func() {
		ui.Row().Style(fullRow(9)).Children(func() {
			sprite(tileIcon, l.height(31, 42))
			ui.Text("登录授权").Style(heading(l.height(21, 26)))
			ui.Box().Style(flex())
			if !l.narrow {
				ui.Text("国际中文服").Style(s.FontSize(13), s.TextColor(gold))
			}
			d.networkButton(31)
		})
		divider()
		ui.Text("保存后启动助手会登录游戏，请先结束对局。").Style(s.FontSize(13), s.TextColor(soft))
		emailLabel := ui.Text("游戏邮箱").Style(s.FontSize(13), s.TextColor(gold))
		ui.TextInput(d.email).Placeholder("name@example.com").Label("游戏邮箱输入框").LabelledBy(emailLabel).Style(fieldStyle(), s.Width(s.Fill)).Disabled(d.working)
		passwordLabel := ui.Text("游戏密码").Style(s.FontSize(13), s.TextColor(gold))
		ui.TextInput(d.password).Password(true).Placeholder("输入游戏密码").OnSubmit(d.authorize).Label("游戏密码输入框").LabelledBy(passwordLabel).Style(fieldStyle(), s.Width(s.Fill)).Disabled(d.working)
		ui.Show(func() bool { return d.settings.Get().Enabled }, func() {
			ui.Text("定时已启用，验证后将使用新账户。").Style(s.FontSize(12), s.TextColor(peach))
		})
		ui.Row().Style(fullRow(8), s.Padding(l.height(2, 6), 0, 0, 0)).Children(func() {
			ui.Show(d.connected, func() {
				button("取消更换", dark, 39, 15, d.cancelAccountChange).Disabled(d.working)
			})
			ui.Show(func() bool { return d.busy.Get() == "验证中" }, func() {
				button("正在验证…", sun, 39, 17, d.authorize, flex()).Disabled(true)
			}, func() {
				button("验证并保存", sun, 39, 17, d.authorize, flex()).Disabled(d.working)
			})
		})
	})
	ui.Box().Style(s.Grow(1))
}

func (d *desk) cancelAccountChange() {
	d.email.Set("")
	d.password.Set("")
	d.editing.Set(false)
}

func (d *desk) authorize() {
	if d.working() {
		return
	}
	email, password := d.email.Peek(), d.password.Peek()
	d.password.Set("")
	d.work("验证中", func() (func(), error) {
		if _, err := d.session.remember(d.lifetime, email, password); err != nil {
			if errors.Is(err, errLoginStored) {
				return func() {
					d.email.Set("")
					d.clearQueries()
					d.connected.Set(true)
					d.editing.Set(false)
				}, err
			}
			return nil, err
		}
		return func() {
			d.email.Set("")
			d.clearQueries()
			// Verification already read the balance and today's revive status.
			a := d.session.account
			d.accountID = a.accountID
			d.results[keyRevive].Set(&queryResult{Tool: keyRevive, Checked: d.session.profileAt, Data: a.coins()})
			d.connected.Set(true)
			d.editing.Set(false)
			if d.page.Peek() == homePage && d.session.client != nil && sameLogin(d.loginFile, d.session.identity) {
				d.startRead("month,mail", true)
			}
		}, nil
	})
}

func (d *desk) homeStatus(l layout) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.MaxHeight(l.width(287, 349, 444)), s.Justify(s.Center)).Children(func() {
		d.plaque(l, 0, coinIcon, "复活币", func() string {
			if d.loading[keyRevive].Get() {
				return "查询中"
			}
			result := d.results[keyRevive].Get()
			if result != nil && result.Error != "" && result.Checked.After(d.account.Get().ReviveChecked) {
				return "查询失败"
			}
			v, now := d.account.Get(), d.clock.Get()
			if d.settings.Get().AutoBuyGifts && currentReviveDay(v.ReviveChecked, now) {
				coins := v.coins()
				if result != nil {
					if recent, ok := result.Data.(coinInfo); ok && recent.Balance == v.Balance && currentReviveDay(result.Checked, now) {
						coins.allowance = recent.allowance
					}
				}
				if coins.canPlan() && coins.Balance >= greenPrice {
					_, err := coins.purchasePreview()
					if errors.Is(err, errGiftLimit) {
						return "额度不足"
					}
					if coins.allowance.blocked != nil {
						return "待核实"
					}
				}
			}
			return claimLabel(v, now)
		}, func() { d.openTool(keyRevive) })
		d.plaque(l, 1, jadeIcon, "月卡辉玉", d.monthLabel, func() { d.openTool(keyMonth) })
		ui.DynamicOn(func() string {
			v := d.settings.Get()
			switch {
			case v.Enabled:
				return "下次执行"
			case v.Mode == "random":
				return "随机时段"
			default:
				return "预设时间"
			}
		}, func(label string) {
			d.plaque(l, 2, dateIcon, label, d.nextRun.Get, func() { d.open(settingsPage) })
		})
	})
	ui.Row().Style(fullRow(l.width(6, 11, 15)), s.Padding(l.height(6, 12), l.width(5, 16, 23), l.height(8, 16)), s.NoShrink(true)).Children(func() {
		h := l.height(38, 48)
		font := l.width(14, 16, 18)
		d.refreshButton(h, font)
		d.executeButton(h, font)
		d.scheduleButton(h, font)
	})
}

var playIcon = lineIcon("M6 4L20 12L6 20Z")
var dismissIcon = lineIcon("M6 6L18 18M6 18L18 6")

// Keep feedback beside the controls so the tool dock stays usable.
func (d *desk) homeNotice(l layout) {
	ui.Row().Style(s.Position(s.Absolute), s.Left(l.width(8, 16, 24)), s.Bottom(l.height(14, 24)),
		s.Width(s.Percent(l.width(34, 38, 41))), s.MaxWidth(300), s.Padding(12, 8, 12, 13), s.Gap(5), s.Align(s.Center)).
		Draw(frame(dark)).Children(func() {
		ui.Column().Style(flex(), s.Gap(6)).Children(func() {
			ui.Text(func() string {
				return strings.ReplaceAll(d.notice.Get(), " · ", "\n")
			}).Style(s.Width(s.Fill), s.FontSize(l.width(13, 14, 15)), s.LineHeight(1.45), s.MaxLines(8)).Selectable().Tooltip(d.notice)
			ui.Show(func() bool { return d.refreshError.Get() != "" && d.notice.Get() == d.refreshError.Get() }, func() { d.networkButton(30) })
		})
		ui.ButtonBase().Label("关闭提示").Tooltip("关闭提示").OnClick(d.dismissNotice).
			Style(s.Width(24), s.Height(28), s.Cursor(s.CursorPointer)).Children(func() { glyph(dismissIcon, 19, gold) })
	})
}

func (d *desk) executeButton(h, font float32) {
	tip := func() string {
		s := d.settings.Get()
		text := "立即领取复活币。"
		if s.MonthTicket {
			text += "有月卡时一并领取辉玉。"
		}
		if s.AutoBuyGifts {
			text += "自动购买礼物每天最多花 " + formatCoins(giftDailyLimit) + " 铜币。"
		}
		if s.MailAttachments {
			text += "最后领取邮件附件。"
		}
		return text + "请先结束对局。"
	}
	ui.Show(func() bool { return d.busy.Get() == "执行中" }, func() {
		button("执行中…", sun, h, font, d.executeNow, flex(), s.Padding(0, 4)).Disabled(true).DimDisabled(false)
	}, func() {
		iconButton("立即执行", playIcon, sun, h, font, d.executeNow, flex(), s.Padding(0, 4)).
			Tooltip(tip).Description(tip).Disabled(d.working).DimDisabled(false).Style(s.When(d.working, s.Opacity(.82)))
	})
}

func (d *desk) executeNow() {
	if d.working() || !d.connected.Peek() || d.editing.Peek() {
		return
	}
	if d.form.dirty() {
		d.open(settingsPage)
		d.form.message.Set("未保存：请先保存设置，再回首页执行")
		return
	}
	d.unscheduleRead()
	settings, login, accountID := d.settings.Peek(), d.loginFile, d.accountID
	month := d.results[keyMonth].Peek()
	mail := d.results[keyMail].Peek()
	d.work("执行中", func() (func(), error) {
		result, err := d.session.runNow(d.lifetime, settings, login, accountID)
		return func() {
			if !sameLogin(login, d.loginFile) {
				return
			}
			if result.revive != nil && result.revive.Checked.Equal(d.account.Peek().Updated) {
				d.accountID = result.accountID
				d.results[keyRevive].Set(result.revive)
				if settings.MonthTicket {
					month = result.month
				}
				d.results[keyMonth].Set(month)
				if settings.MailAttachments {
					mail = result.mail
					d.results[keyBag].Set(result.bag)
				}
				d.results[keyMail].Set(mail)
			}
			if err == nil {
				d.briefNotice(result.message)
			} else if result.message != "" {
				d.notice.Set(result.message + " · " + err.Error())
			}
		}, err
	})
}

func (d *desk) refreshButton(h, font float32) {
	cell := s.Of(flex(), s.Padding(0, 4))
	ui.Show(func() bool { return d.busy.Get() == "查询中" }, func() {
		ui.ButtonBase().Label("取消查询").OnClick(d.cancelQuery).Draw(frame(plum)).
			Style(cell, s.Height(h), s.Gap(8), s.Cursor(s.CursorPointer)).Children(func() {
			ui.Text(func() string {
				if font <= 14 && d.refreshingAll() {
					return "取消"
				}
				return "取消查询"
			}).Style(heading(font))
			ui.Show(d.refreshingAll, func() {
				ui.Text(func() string {
					p := d.progress.Get()
					return fmt.Sprintf("%d/%d", p.done, p.total)
				}).Style(s.FontSize(font-2), s.TextColor(gold))
			})
		})
	}, func() {
		ui.DynamicOn(d.refreshError.Get, func(issue string) {
			icon, tone := refreshIcon, azure
			tip := fmt.Sprintf("同步账户、铜币、定时状态及全部 %d 项只读工具。请避开对局。", len(toolCatalog))
			if issue != "" {
				icon, tone = warningIcon, plum
				tip = issue + "\n" + tip
			}
			iconButton("刷新全部", icon, tone, h, font, func() { d.query("all") }, cell).
				Tooltip(tip).Description(tip).Disabled(d.working).DimDisabled(false).Style(s.When(d.working, s.Opacity(.82)))
		})
	})
}

func (d *desk) monthLabel() string {
	if d.loading[keyMonth].Get() {
		return "查询中"
	}
	result := d.results[keyMonth].Get()
	if result == nil {
		return "待查询"
	}
	if result.Error != "" {
		return "查询失败"
	}
	t := result.Data.(ticketInfo)
	now := d.clock.Get()
	if !t.current(result.Checked, now) {
		return "待刷新"
	}
	return t.label()
}

func (d *desk) plaque(l layout, idx, icon int, label string, value func() string, action func()) {
	size := l.width(46, 66, 85)
	font := l.width(21, 28, 37)
	if l.short {
		size = min(size, 55)
		font = min(font, 26)
	}
	if l.large {
		size = 97
		font = 40
	}
	ui.ButtonBase().Label(label).Description(value).Tooltip(func() string { return label + " · " + value() }).OnClick(action).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, l.width(21, 31, 40), 0, l.width(25, 41, 62)),
		s.Cursor(s.CursorPointer), s.Gap(l.width(4, 9, 12))).Draw(func(p *ui.Painter, r ui.Rect) {
		src := [3]ui.Rect{{X: 50, Y: 0, W: 1674, H: 290}, {X: 50, Y: 290, W: 1674, H: 290}, {X: 50, Y: 580, W: 1674, H: 299}}
		if p.Pressed() {
			r.Y += 2
		} else if p.Hovered() {
			r.Y -= 2
		}
		p.ImageRegion(signs(), src[idx], r)
	}).Children(func() {
		ui.Row().Style(fullRow(l.width(5, 10, 13)), s.Padding(l.height(10, 15), 0, 0, 0)).Children(func() {
			sprite(icon, size)
			ui.Text(label).Style(heading(font), flex(), s.TextColor(cream))
			ui.Box().Style(s.Width(1), s.Height(size*.63), s.Background(gold.Alpha(.8)), s.NoShrink(true))
			ui.Row().Style(s.Align(s.Center), s.Justify(s.Center), s.Width(s.Percent(34)), s.NoShrink(true)).Children(func() {
				ui.DynamicOn(value, func(text string) { plaqueStatus(l, text) })
			})
		})
	})
}

func (d *desk) scheduleButton(h, font float32) {
	ui.DynamicOn(func() string {
		s := d.settings.Get()
		if s.Enabled {
			return "停用定时"
		}
		if s.CleanupPending {
			return "清理系统任务"
		}
		return "启用定时"
	}, func(label string) {
		size, icon := font, clockIcon
		if label == "清理系统任务" {
			size, icon = min(font, 14), nil
		}
		iconButton(label, icon, dark, h, size, func() {
			if label != "启用定时" {
				d.work("停用中", func() (func(), error) {
					msg, err := d.m.pause(unregister)
					return func() {
						if err == nil && (strings.Contains(msg, "仍在") || strings.Contains(msg, "系统任务未移除")) {
							d.notice.Set(msg)
						}
					}, err
				})
				return
			}
			if d.form.dirty() {
				d.open(settingsPage)
				return
			}
			d.work("启用中", func() (func(), error) { return nil, d.m.settingEnabled(true) })
		}, flex(), s.Padding(0, 4)).Disabled(d.working).DimDisabled(false).Style(s.When(d.working, s.Opacity(.82)))
	})
}

var warningIcon = lineIcon("M22 12A10 10 0 1 1 2 12A10 10 0 1 1 22 12 M12 6V13 M12 17V17.2")

// The whole plaque opens the details. The description and tooltip retain
// the full status for symbols, including the two independent check marks.
func plaqueStatus(l layout, text string) {
	size := l.width(21, 26, 30)
	switch text {
	case rewardClaimed:
		claimedSeal(l)
	case "查询失败", "读取失败":
		glyph(warningIcon, size, peach)
	case "待刷新":
		glyph(clockIcon, size, gold)
	case "查询中":
		ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
			for range 3 {
				ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(gold))
			}
		})
	default:
		if text == "待查询" {
			text = "—"
		}
		ui.Text(text).Style(s.Width(s.Fill), s.FontSize(l.width(15, 19, 23)), s.FontWeight(s.Bold), s.TextAlign(s.Center), s.TextColor(gold), s.SingleLine(true))
	}
}

func claimedSeal(l layout) {
	size := l.height(35, l.width(37, 44, 52))
	ui.Box().Style(s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
		circle := func(inset float32, from, to s.Color) {
			d := r.W - 2*inset
			p.FillGradient(ui.Rect{X: r.X + inset, Y: r.Y + inset, W: d, H: d}, ui.LinearGradient{Angle: 160, From: from, To: to}, d/2)
		}
		circle(0, cream, bronze)
		circle(2, s.Hex("#286760"), s.Hex("#112c34"))
		circle(4, gold, bronze)
		circle(5, s.Hex("#3c9583"), s.Hex("#165151"))
	}).Children(func() { glyph(tickIcon, size*.67, cream) })
}

func (d *desk) dock(l layout) {
	iconSize := l.width(42, 54, 69)
	if l.short {
		iconSize = min(46, iconSize)
	}
	if l.large {
		iconSize = 84
	}
	font := l.width(12, 14, 17)
	ui.Row().Style(fullRow(l.width(2, 5, 7)), s.NoShrink(true), s.Padding(l.height(3, 7), 0, 0, 0)).Children(func() {
		for _, key := range []toolKey{keyRecords, keyTasks, keyBag, keyShop, keyCharacters, ""} {
			label, icon := "全部工具", bookIcon
			if key != "" {
				label, icon = toolByKey(key).Title, toolIcons[key]
			}
			ui.ButtonBase().Label(label).OnClick(func() { d.openTool(key) }).Style(flex(), s.Direction(s.Vertical), s.Cursor(s.CursorPointer)).Children(func() {
				sprite(icon, iconSize)
				ui.Row().Style(fullRow(0), s.Justify(s.Center), s.Height(l.width(25, 28, 33))).Draw(frame(dark)).Children(func() {
					ui.Text(label).Style(heading(font), s.TextColor(gold))
				})
			})
		}
	})
}

func localDate(sec uint64) string {
	if sec == 0 {
		return "—"
	}
	return time.Unix(int64(sec), 0).Local().Format("2006-01-02 15:04")
}

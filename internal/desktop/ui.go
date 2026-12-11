package desktop

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func desktop(m Manager, smoke bool) {
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{Title: "雀魂助手", Width: 600, Height: 580, MinWidth: 530, MinHeight: 500,
			Content: ui.View(func() { deskView(m, smoke) })})
		if runtime.GOOS == "darwin" {
			if err := mygo.App.Dock.SetIcon(windowMark()); err != nil {
				log.Printf("Dock icon: %v", err)
			}
		} else if err := win.SetIcon(windowMark()); err != nil {
			log.Printf("window icon: %v", err)
		}
		if smoke {
			go func() {
				time.Sleep(1400 * time.Millisecond)
				win.Update(func() { fmt.Println("MyGo native window smoke passed"); mygo.App.Quit() })
			}()
		}
	})
	if e := mygo.App.Run(); e != nil {
		log.Fatal(e)
	}
}
func deskView(m Manager, smoke bool) {
	initial, e := m.settings()
	msg := ""
	if e != nil {
		msg = "设置读取失败：" + e.Error()
	}
	banner := ui.NewSignal(msg)
	have := false
	if !smoke {
		if p, e := m.credential(); e == nil {
			clear(p)
			have = true
		}
	}
	cached := m.accountView()
	profile := ui.NewSignal(cached)
	connected := ui.NewSignal(have || smoke && !cached.Updated.IsZero())
	editing := ui.NewSignal(!(have || smoke && !cached.Updated.IsZero()))
	tab := ui.NewSignal(0)
	mail, pass := ui.NewSignal(""), ui.NewSignal("")
	start, end := ui.NewSignal(initial.Start), ui.NewSignal(initial.End)
	runMode := ui.NewSignal(0)
	if initial.Mode == "random" {
		runMode = ui.NewSignal(1)
	}
	buy, on, busy := ui.NewSignal(initial.Buy), ui.NewSignal(initial.Enabled), ui.NewSignal(false)
	catchUp := ui.NewSignal(initial.CatchUp)
	monthTicket := ui.NewSignal(initial.MonthTicket)
	pending := ui.NewSignal(initial.CleanupPending)
	readLatest := func() string {
		entries, e := m.history()
		if e != nil {
			return ""
		}
		for _, entry := range entries {
			// Older builds placed manual status results in this log. Do not echo a balance.
			if strings.HasPrefix(entry.Text, "余额 ") {
				continue
			}
			return entry.Time + "  ·  " + entry.Text
		}
		return ""
	}
	latest := ui.NewSignal(readLatest())
	saving := ui.NewSignal(false)
	saved := ui.NewSignal("")
	savedForm := ui.NewSignal(Settings{Mode: initial.Mode, Start: initial.Start, End: initial.End, Buy: initial.Buy, CatchUp: initial.CatchUp, MonthTicket: initial.MonthTicket})
	refreshing := ui.NewSignal(false)
	nextRun := ui.NewSignal(m.planText())
	ctx := ui.Current()
	ctx.SetThemes(ui.LightTheme().WithAccent(s.Hex("#226754")), ui.DarkTheme().WithAccent(s.Hex("#71C7AB")))
	if !smoke {
		closed := make(chan struct{})
		ui.OnCleanup(func() { close(closed) })
		go func() {
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-closed:
					return
				case <-ticker.C:
					ctx.Post(func() {
						if !busy.Get() {
							nextRun.Set(m.planText())
							latest.Set(readLatest())
							profile.Set(m.accountView())
							if stored, err := m.settings(); err == nil {
								on.Set(stored.Enabled)
								pending.Set(stored.CleanupPending)
							}
						}
					})
				}
			}
		}()
	}
	work := func(fn func() (string, error), after func(), quiet ...bool) {
		if busy.Get() {
			return
		}
		silent := len(quiet) > 0 && quiet[0]
		busy.Set(true)
		if silent {
			banner.Set("")
			refreshing.Set(true)
		} else {
			banner.Set("正在处理…")
		}
		go func() {
			result, e := fn()
			ctx.Post(func() {
				busy.Set(false)
				if silent {
					refreshing.Set(false)
				}
				if e != nil {
					banner.Set(e.Error())
				} else {
					banner.Set("")
					if strings.Contains(result, "仍在") || strings.Contains(result, "系统任务未移除") {
						banner.Set(result)
					}
					if after != nil {
						after()
					}
				}
				latest.Set(readLatest())
				profile.Set(m.accountView())
				if v, err := m.settings(); err == nil {
					on.Set(v.Enabled)
					pending.Set(v.CleanupPending)
					savedForm.Set(v)
				}
				nextRun.Set(m.planText())
			})
		}()
	}
	current := func() Settings {
		mode := "fixed"
		if runMode.Get() == 1 {
			mode = "random"
		}
		return Settings{Mode: mode, Start: start.Get(), End: end.Get(), Buy: buy.Get(), CatchUp: catchUp.Get(), MonthTicket: monthTicket.Get()}
	}
	dirty := func() bool {
		a, b := current(), savedForm.Get()
		return a.Mode != b.Mode || a.Start != b.Start || (a.Mode == "random" && a.End != b.End) || a.Buy != b.Buy || a.CatchUp != b.CatchUp || a.MonthTicket != b.MonthTicket
	}
	save := func() {
		if busy.Get() {
			return
		}
		v := current()
		busy.Set(true)
		saving.Set(true)
		saved.Set("")
		banner.Set("")
		go func() {
			err := m.save(v)
			ctx.Post(func() {
				busy.Set(false)
				saving.Set(false)
				if err != nil {
					saved.Set("未保存：" + err.Error())
					return
				}
				savedForm.Set(v)
				saved.Set("已保存")
				nextRun.Set(m.planText())
			})
		}()
	}
	bg := s.LightDark(s.Hex("#F5F6F3"), s.Hex("#151A18"))
	surface := s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1B211F"))
	outline := s.LightDark(s.Hex("#DCE3DD"), s.Hex("#333D38"))
	accentBG := s.LightDark(s.Hex("#E5F1EB"), s.Hex("#263A32"))
	ink := s.LightDark(s.Hex("#172A24"), s.Hex("#EEF4F0"))
	muted := s.LightDark(s.Hex("#4E6359"), s.Hex("#B3C4BA"))
	card := s.Of(s.Width(s.Fill), s.Padding(17, 19), s.Gap(10), s.Background(surface), s.BorderWidth(1), s.BorderColor(outline), s.Radius(14))
	section := s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(ink))
	body := s.Of(s.FontSize(13), s.TextColor(muted))
	field := s.Of(s.Width(s.Fill), s.MinHeight(36))
	row := s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center))
	label := s.Of(s.FontSize(12), s.TextColor(muted))
	statusGood := s.LightDark(s.Hex("#175745"), s.Hex("#A3DBC8"))
	state := func() string {
		switch {
		case pending.Get():
			return "待清理"
		case on.Get():
			return "已启用"
		default:
			return "未启用"
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(bg), s.Padding(17, 24, 13), s.Gap(12)).Children(func() {
		ui.Row().Style(row, s.Gap(13)).Children(func() {
			ui.Image(appMark).Style(s.Width(36), s.Height(36), s.NoShrink(true))
			ui.Text("雀魂助手").Style(s.FontSize(21), s.FontWeight(s.Bold), s.TextColor(ink))
		})
		ui.Tabs(tab, "首页", "设置", "帮助").Style(s.Width(s.Fill), s.BorderWidth(0, 0, 1, 0), s.BorderColor(outline))
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 12, 0, 0)).Children(func() {
				ui.TabPanels(tab, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						ui.Show(connected, func() {
							ui.Column().Style(card).Children(func() {
								ui.Row().Style(row).Children(func() {
									ui.Column().Style(s.Gap(5), s.Grow(1)).Children(func() {
										ui.Text(func() string {
											v := profile.Get()
											if v.Updated.IsZero() {
												return "账户已保存"
											}
											if v.Nickname == "" {
												return "未设置昵称"
											}
											return v.Nickname
										}).Style(s.FontSize(23), s.FontWeight(s.Bold), s.TextColor(ink), s.MaxLines(1))
									})
									ui.Show(refreshing, func() { ui.Button("刷新中…").Disabled(true) }, func() {
										ui.Button("刷新状态").Disabled(busy).OnClick(func() { work(func() (string, error) { return m.run("query") }, nil, true) })
									})
								})
								ui.Row().Style(row, s.Padding(4, 0)).Children(func() {
									ui.Column().Style(s.Width(0), s.Grow(1), s.Background(bg), s.Radius(9), s.Padding(10), s.Gap(5)).Children(func() {
										ui.Text("铜币余额").Style(body)
										ui.Text(func() string {
											v := profile.Get()
											if v.Updated.IsZero() {
												return "—"
											}
											return formatCoins(v.Balance)
										}).Style(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(ink))
									})
									ui.Column().Style(s.Width(0), s.Grow(1), s.Background(bg), s.Radius(9), s.Padding(10), s.Gap(5)).Children(func() {
										ui.Text("复活币").Style(body)
										ui.Text(func() string { return claimLabel(profile.Get(), time.Now()) }).Style(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(ink), s.MaxLines(1))
									})
								})
								ui.Row().Style(row).Children(func() {
									ui.Text(func() string {
										v := profile.Get()
										if v.Updated.IsZero() {
											return "还没查过余额"
										}
										return "更新于 " + v.Updated.Local().Format("01-02 15:04")
									}).Style(body, s.Grow(1), s.MinWidth(0))
									ui.Show(func() bool { return !editing.Get() }, func() {
										ui.Button("更换账户").Disabled(busy).OnClick(func() { editing.Set(true) })
									})
								})
							})
						})
						ui.Show(func() bool { return !editing.Get() && (connected.Get() || on.Get() || pending.Get()) }, func() {
							ui.Column().Style(card).Children(func() {
								ui.Row().Style(row).Children(func() {
									ui.Text("自动领取").Style(section, s.Grow(1))
									ui.Show(on, func() {
										ui.Text(state).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(statusGood), s.Background(accentBG), s.Padding(4, 9), s.Radius(12))
									}, func() {
										ui.Text(state).Style(label, s.Background(bg), s.Padding(4, 9), s.Radius(12))
									})
								})
								ui.Row().Style(row).Children(func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
										ui.Text("下次领取").Style(label)
										ui.Text(func() string {
											if on.Get() {
												return strings.TrimPrefix(nextRun.Get(), "下次：")
											}
											return "—"
										}).Style(s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(ink))
									})
									ui.Show(on, func() {
										ui.Button("停用定时").Disabled(busy).OnClick(func() {
											work(func() (string, error) { return m.pause(unregister) }, nil)
										})
									}, func() {
										ui.Show(pending, func() {
											ui.Button("清理系统任务").Disabled(busy).OnClick(func() {
												work(func() (string, error) { return m.pause(unregister) }, nil)
											})
										}, func() {
											ui.Show(connected, func() {
												ui.PrimaryButton("启用定时").Disabled(busy).OnClick(func() {
													if dirty() {
														tab.Set(1)
														return
													}
													work(func() (string, error) { return "", m.settingEnabled(true) }, nil)
												})
											})
										})
									})
								})
								ui.Show(func() bool { return latest.Get() != "" }, func() {
									ui.Column().Style(s.Width(s.Fill), s.Gap(3), s.Padding(9, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(outline)).Children(func() {
										ui.Text("上次运行").Style(label)
										ui.Text(latest).Style(body).Selectable()
									})
								})
							})
						})
						ui.Show(editing, func() {
							ui.Column().Style(card).Children(func() {
								ui.Row().Style(row).Children(func() {
									ui.Text("登录授权").Style(section, s.Grow(1))
								})
								ui.Text("登录可能使网页端下线。").Style(body)
								ui.Show(editing, func() {
									ui.Column().Style(s.Width(s.Fill), s.Gap(7), s.Padding(4, 0, 0, 0)).Children(func() {
										ui.Text("游戏邮箱").Style(body)
										ui.TextInput(mail).Placeholder("name@example.com").Label("游戏邮箱").Style(field)
										ui.Text("游戏密码").Style(body)
										ui.TextInput(pass).Password(true).Placeholder("密码不回显").Label("游戏密码").Style(field)
										ui.Row().Style(row, s.Justify(s.End)).Children(func() {
											ui.Show(connected, func() {
												ui.Button("取消更换").Disabled(busy).OnClick(func() { mail.Set(""); pass.Set(""); editing.Set(false) })
											})
											ui.PrimaryButton("验证并保存").Disabled(busy).OnClick(func() {
												email, pwd := mail.Get(), pass.Get()
												pass.Set("")
												work(func() (string, error) { return m.remember(email, pwd) }, func() { mail.Set(""); connected.Set(true); editing.Set(false) })
											})
										})
									})
								})
							})
						})
					})
				}, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						ui.Column().Style(card).Children(func() {
							ui.Text("领取时间").Style(section)
							ui.Segmented(runMode, "固定时间", "随机时段").FillEqually()
							ui.Row().Style(row, s.Align(s.End)).Children(func() {
								ui.Column().Style(s.Gap(5)).Children(func() {
									ui.Text(func() string {
										if runMode.Get() == 1 {
											return "开始"
										}
										return "每天"
									}).Style(label)
									ui.TextInput(start).Placeholder("10:00").Label("开始时间").Style(s.Width(112), s.MinHeight(34))
								})
								ui.Show(func() bool { return runMode.Get() == 1 }, func() {
									ui.Column().Style(s.Gap(5)).Children(func() {
										ui.Text("结束").Style(label)
										ui.TextInput(end).Placeholder("12:00").Label("结束时间").Style(s.Width(112), s.MinHeight(34))
									})
								})
							})
							ui.Checkbox(catchUp, "错过后当天补领")
						})
						ui.Column().Style(card).Children(func() {
							ui.Text("领取内容").Style(section)
							ui.Checkbox(monthTicket, "顺便领月卡辉玉")
							ui.Text("仅领已购月卡的每日奖励，不续费。").Style(body)
							ui.Checkbox(buy, "自动购买绿色礼物")
							ui.Text("每满 15,000 铜币先买一件，再领复活币。").Style(body)
						})
					})
				}, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						ui.Column().Style(card, s.Background(s.LightDark(s.Hex("#FFF3D9"), s.Hex("#352B20")))).Children(func() {
							ui.Text("账户风险").Style(section)
							ui.Text("如果雀魂提示登录异常，先停用定时。自动领币可能导致账号受限。").Style(body)
							ui.Text("打牌时别刷新，网页端可能会掉线。定时登录也一样。").Style(body)
							ui.Row().Style(row).Children(func() {
								ui.Button("查看雀魂服务协议").OnClick(func() { ctx.OpenURL("https://www.maj-soul.com/#/service_bar") })
							})
						})
						ui.Column().Style(card).Children(func() {
							ui.Text("定时领取").Style(section)
							ui.Text("关掉窗口也能领币。电脑要开机、登录系统并联网。").Style(body)
							ui.Text("时间以这台电脑为准。").Style(body)
						})
						ui.Column().Style(card).Children(func() {
							ui.Text("领币与礼物").Style(section)
							ui.Text("仅支持国际中文服。复活币目前只适配雀豪，余额低于 18,000 才能领。今天领过就不再领，礼物不够就不买。").Style(body)
						})
						ui.Column().Style(card).Children(func() {
							ui.Text("关于").Style(section)
							ui.Text("作者：月离").Style(body)
							ui.Row().Style(row).Children(func() {
								ui.Button("GitHub").OnClick(func() { ctx.OpenURL("https://github.com/Yuelioi/majsoul-assistant") })
								ui.Button("月离万事屋").OnClick(func() { ctx.OpenURL("https://www.yuelili.com/") })
								ui.Button("B站").OnClick(func() { ctx.OpenURL("https://space.bilibili.com/4279370") })
							})
						})

					})

				})
			})
		})
		ui.Show(func() bool { return tab.Get() == 1 }, func() {
			ui.Row().Style(row, s.Justify(s.End), s.Padding(9, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(outline), s.NoShrink(true)).Children(func() {
				ui.Text(func() string {
					if saving.Get() {
						return "正在保存…"
					}
					if strings.HasPrefix(saved.Get(), "未保存：") {
						return saved.Get()
					}
					if dirty() {
						return "有未保存的修改"
					}
					return saved.Get()
				}).Style(body, s.MinWidth(0), s.Grow(1), s.MaxLines(2))
				ui.PrimaryButton("保存设置").Disabled(func() bool { return busy.Get() || !dirty() }).OnClick(save)
			})
		})
		ui.Show(func() bool { return banner.Get() != "" }, func() {
			ui.Row().Style(row, s.Padding(8, 12), s.Radius(9), s.Background(accentBG), s.NoShrink(true)).Children(func() {
				ui.Text(banner).Style(body, s.Grow(1), s.MinWidth(0)).Selectable()
				ui.Button("关闭提示").OnClick(func() { banner.Set("") })
			})
		})
	})
}
func formatCoins(v int) string {
	s := fmt.Sprint(v)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
func claimLabel(v AccountView, now time.Time) string {
	if v.Updated.IsZero() {
		return "待查询"
	}
	if v.Updated.Local().Format("2006-01-02") != now.In(time.Local).Format("2006-01-02") {
		return "待刷新"
	}
	if v.Claimed {
		return "已领取"
	}
	return "未领取"
}

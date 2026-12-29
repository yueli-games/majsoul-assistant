package desktop

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/yueli-games/majsoul-assistant/internal/appupdate"
)

var downloadIcon = lineIcon("M12 3V15M6 9L12 15L18 9M4 15V20H20V15")

func (d *desk) updateButton() {
	u := d.updates
	show := func() {
		if p, e := d.m.updateSettings(); e != nil {
			u.message.Set(updateProblem(e))
		} else if u.phase.Peek() != updateChecking {
			u.sync(p)
		}
		u.autoDialog = false
		u.open.Set(true)
	}
	ui.Show(d.hasUpdate, func() {
		iconButton("发现新版", downloadIcon, plum, 38, 15, show)
	}, func() {
		iconButton("软件更新", downloadIcon, dark, 38, 15, show)
	})
}

func currentBuild() string {
	if v := appupdate.Version(); v != "" {
		return "v" + v
	}
	return "开发版"
}

func (d *desk) updateDialog() {
	u := d.updates
	ui.Watch(u.open.Get, func(open, _ bool) {
		if !open && u.phase.Peek() >= updateDownloading {
			u.open.Set(true)
		}
	})
	ui.DialogBase(u.open, func(back, box ui.Element) {
		back.Style(s.Background(ink.Alpha(.68)))
		box.Label("助手更新").Draw(frame(panel)).Style(s.Width(s.Percent(92)), s.MaxWidth(536),
			s.MaxHeight(s.Percent(94)), s.TextColor(cream), s.Padding(20, 24, 19), s.Gap(12))
		ui.Row().Style(fullRow(10), s.NoShrink(true)).Children(func() {
			glyph(downloadIcon, 24, gold)
			ui.Text("软件更新").Style(heading(22))
			ui.Text(currentBuild()).Style(s.TextColor(soft), s.FontSize(14))
			ui.Box().Style(flex())
			ui.Show(func() bool { return u.phase.Get() < updateDownloading }, func() {
				ui.ButtonBase().Label("关闭更新").Tooltip("关闭").OnClick(func() { u.open.Set(false) }).
					Style(s.Width(28), s.Height(28), s.Cursor(s.CursorPointer)).Children(func() { glyph(dismissIcon, 19, gold) })
			})
		})
		divider()
		ui.Show(func() bool { return u.phase.Get() >= updateDownloading }, d.updateProgress, func() {
			d.updateChoices()
			ui.Show(func() bool { return u.phase.Get() == updateAvailable }, d.updateOffer, d.updateStatus)
		})
	})
}

func (d *desk) updateChoices() {
	u := d.updates
	checking := func() bool { return u.phase.Get() == updateChecking }
	ui.Row().Style(fullRow(9), s.NoShrink(true)).Children(func() {
		ui.Text("更新渠道").Style(heading(16))
		for _, ch := range []struct {
			label string
			value appupdate.Channel
		}{
			{"GitHub 直连", appupdate.GitHub}, {"ghproxy", appupdate.Proxy},
		} {
			ui.DynamicOn(func() bool { return u.prefs.Get().Channel == ch.value }, func(on bool) {
				color := dark
				if on {
					color = sun
				}
				button(ch.label, color, 37, 15, func() { d.selectChannel(ch.value) }, flex()).Disabled(checking)
			})
		}
	})
	ui.DynamicOn(func() bool { return u.prefs.Get().ManualOnly }, func(manual bool) {
		auto := ui.NewSignal(!manual)
		ui.Checkbox(auto, "每天自动检查一次").Style(s.FontSize(14)).Disabled(checking)
		ui.Watch(auto.Get, func(on, _ bool) {
			if on == !u.prefs.Peek().ManualOnly {
				return
			}
			if !d.updateOption(func(p *updatePreferences) bool { p.ManualOnly = !on; return true }) {
				auto.Set(!u.prefs.Peek().ManualOnly)
			}
		})
	})
	ui.Show(func() bool { return u.prefs.Get().Channel == appupdate.Proxy }, func() {
		paragraph("通过第三方 ghproxy.net 获取公开文件，不发送游戏账户信息。")
	})
}

func (d *desk) updateStatus() {
	u := d.updates
	ui.Row().Style(fullRow(12), s.MinHeight(54), s.NoShrink(true)).Children(func() {
		ui.Column().Style(flex(), s.Gap(5)).Children(func() {
			ui.Show(func() bool { return u.message.Get() != "" }, func() {
				ui.DynamicOn(u.message.Get, func(message string) {
					color := peach
					if message == appupdate.ErrNotPublished.Error() || message == appupdate.ErrUnavailable.Error() {
						color = soft
					}
					ui.Text(message).Style(s.FontSize(14), s.TextColor(color), s.Width(s.Fill))
				})
			}, func() {
				ui.Text(func() string {
					switch u.phase.Get() {
					case updateChecking:
						return "正在检查新版本…"
					case updateCurrent:
						return "已是最新版本"
					}
					return "发现新版时提醒，确认后才安装。"
				}).Style(s.FontSize(15), s.TextColor(cream), s.Width(s.Fill))
			})
			ui.Show(func() bool { return !u.prefs.Get().LastCheck.IsZero() && u.phase.Get() != updateChecking }, func() {
				ui.Text(func() string { return "上次检查  " + u.prefs.Get().LastCheck.Local().Format("01-02 15:04") }).Style(s.TextColor(soft), s.FontSize(13))
			})
		})
		ui.Show(func() bool { return u.phase.Get() == updateChecking }, func() {
			button("取消检查", dark, 38, 15, u.stop)
		}, func() {
			iconButton("检查更新", refreshIcon, sun, 38, 15, func() { d.checkForUpdate(false) })
		})
	})
}

func (u *updateView) stop() {
	if u.cancel != nil {
		u.cancel()
	}
}

func (d *desk) updateOffer() {
	u := d.updates
	offer := u.offer.Peek()
	if offer == nil {
		return
	}
	ui.Row().Style(fullRow(8), s.NoShrink(true)).Children(func() {
		ui.Text("发现新版 v"+offer.Version).Style(heading(18), s.TextColor(gold))
		ui.Box().Style(flex())
		ui.Text(fmt.Sprintf("%.1f MB", float64(offer.Bytes)/1e6)).Style(s.FontSize(14), s.TextColor(soft))
		ui.ButtonBase().Label("重新检查").Tooltip("重新检查").Style(s.Width(26), s.Height(26), s.Cursor(s.CursorPointer)).OnClick(func() { d.checkForUpdate(false) }).Children(func() { glyph(refreshIcon, 16, gold) })
	})
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(115), s.MinHeight(44), s.Background(ink.Alpha(.64)), s.Radius(6)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(5)).Children(func() {
			for line := range strings.SplitSeq(offer.Notes, "\n") {
				if line = strings.TrimSpace(line); line != "" {
					paragraph(strings.TrimPrefix(line, "- "))
				}
			}
		})
	})
	ui.Text(func() string {
		if why := d.installBlock(); why != "" {
			return why
		}
		if e := u.message.Get(); e != "" {
			return e + "。重试前请先结束对局。"
		}
		if !d.connected.Get() {
			return "安装完成后助手将自动重启。"
		}
		return "重启后会用已保存的账户登录雀魂，请先结束对局。"
	}).Style(s.FontSize(14), s.TextColor(peach), s.Width(s.Fill), s.NoShrink(true))
	ui.Row().Style(fullRow(8), s.NoShrink(true)).Children(func() {
		button("跳过此版", dark, 37, 14, d.skipUpdate)
		ui.Box().Style(flex())
		button("稍后", dark, 37, 14, func() { u.open.Set(false) })
		iconButton("更新并重启", downloadIcon, sun, 39, 15, d.installUpdate).Disabled(func() bool { return d.installBlock() != "" })
	})
}

func (d *desk) updateProgress() {
	u := d.updates
	o := u.offer.Peek()
	ui.Row().Style(fullRow(8)).Children(func() {
		ui.Text(func() string {
			switch u.phase.Get() {
			case updateWaiting:
				return "下载完成，等待账户操作结束"
			case updateInstalling:
				return "正在安装，请稍候…"
			default:
				return "正在下载 v" + o.Version
			}
		}).Style(flex(), heading(17))
		ui.Text(func() string {
			return fmt.Sprintf("%.1f / %.1f MB", float64(u.downloaded.Get())/1e6, float64(o.Bytes)/1e6)
		}).Style(s.TextColor(gold), s.FontSize(14))
	})
	ui.ProgressBar(func() float64 { return float64(u.downloaded.Get()) / float64(o.Bytes) }).Style(s.Width(s.Fill), s.Height(9))
	ui.Row().Style(fullRow(10)).Children(func() {
		ui.Text("验证更新包后安装，原有设置和定时任务会保留。").Style(flex(), s.FontSize(14), s.TextColor(soft))
		ui.Show(func() bool { return u.phase.Get() != updateInstalling }, func() { button("取消更新", dark, 36, 14, u.stop) })
	})
}

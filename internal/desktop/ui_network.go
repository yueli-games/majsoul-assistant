package desktop

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/yueli-games/majsoul-go"
)

var signalIcon = lineIcon("M2 8Q12 -1 22 8M5 12Q12 5 19 12M8 16Q12 12 16 16M12 20V20.3")

func (d *desk) networkButton(h float32) {
	iconButton("网络检测", signalIcon, dark, h, 14, d.openNetwork, s.Padding(0, 10), s.NoShrink(true)).
		Tooltip("检查雀魂连接、调整代理或粘贴报告。无需登录")
}

func (d *desk) networkDialog() {
	v := d.network
	ui.Watch(v.open.Get, func(open, _ bool) {
		if !open && v.cancel != nil {
			v.cancel()
		}
	})
	ui.DialogBase(v.open, func(back, box ui.Element) {
		back.Style(s.Background(ink.Alpha(.72)))
		box.Label("雀魂网络检测").Draw(frame(panel)).Style(s.Width(s.Percent(94)), s.MaxWidth(640), s.Height(s.Percent(94)), s.MaxHeight(555),
			s.TextColor(cream), s.Padding(18, 22), s.Gap(10))
		ui.Row().Style(fullRow(10), s.NoShrink(true)).Children(func() {
			glyph(signalIcon, 25, gold)
			ui.Text("网络检测").Style(heading(22))
			ui.Text("免登录").Style(s.FontSize(13), s.TextColor(jade))
			ui.Box().Style(flex())
			ui.ButtonBase().Label("关闭网络检测").Tooltip("关闭").OnClick(func() { v.open.Set(false) }).
				Style(s.Width(28), s.Height(28), s.Cursor(s.CursorPointer)).Children(func() { glyph(dismissIcon, 19, gold) })
		})
		divider()
		ui.Row().Style(fullRow(9), s.NoShrink(true)).Children(func() {
			for i, label := range []string{"跟随系统", "直连", "自定义代理"} {
				ui.DynamicOn(func() bool { return v.mode.Get() == i }, func(on bool) {
					color := dark
					if on {
						color = sun
					}
					button(label, color, 35, 15, func() {
						if v.mode.Peek() != i {
							v.resetResult()
							v.mode.Set(i)
						}
					}, flex(), s.Padding(0, 4)).Disabled(v.running)
				})
			}
			button("保存方式", azure, 35, 14, d.saveNetwork, s.Padding(0, 11)).Disabled(func() bool {
				return d.working() || v.running.Get() || v.value() == v.base.Get()
			}).Tooltip("应用到后续登录、查询和定时领取，不改变软件更新渠道")
		})
		ui.Show(func() bool { return v.value().Mode == customMode }, func() {
			ui.Row().Style(fullRow(8), s.NoShrink(true)).Children(func() {
				ui.TextInput(v.address).Placeholder("http://127.0.0.1:7890 或 socks5://主机:端口").
					OnChange(v.resetResult).Label("代理地址").Style(fieldStyle(), flex()).Disabled(v.running)
				button("粘贴地址", dark, 36, 14, d.pasteProxy, s.Padding(0, 11)).Disabled(v.running)
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(ink.Alpha(.61)), s.Radius(8),
			s.BorderColor(rule), s.BorderWidth(1), s.Padding(12, 15), s.Gap(8)).Children(func() {
			ui.Show(v.running, func() {
				ui.Box().Style(s.Grow(1))
				ui.Row().Style(fullRow(10), s.Justify(s.Center)).Children(func() {
					ui.Spinner().Label("检测中").Style(s.TextColor(gold))
					ui.Text("正在检查版本和网关连接…").Style(heading(17))
				})
				ui.Box().Style(s.Grow(1))
			}, func() {
				ui.DynamicOn(v.report.Get, func(r *networkReport) {
					if r == nil {
						ui.Box().Style(s.Grow(1))
						ui.Row().Style(fullRow(11), s.Justify(s.Center)).Children(func() {
							sprite(tileIcon, 42)
							ui.Text("检查雀魂连接").Style(heading(20), s.TextColor(gold))
						})
						ui.Text("核对游戏版本，测试官方线路和网关握手。").Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(14))
						ui.Text("无需登录，也可粘贴他人的报告查看。").Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(13), s.TextColor(soft))
						ui.Box().Style(s.Grow(1))
						return
					}
					v.renderReport(r)
				})
			})
		})
		ui.Text(func() string {
			if msg := v.message.Get(); msg != "" {
				return msg
			}
			if v.pasted.Get() {
				return "粘贴只供查看。点「开始检测」可检查本机连接。"
			}
			if v.value() != v.base.Get() {
				return "可先检测。保存后，登录和定时领取将使用此设置。"
			}
			return "报告仅含版本、设备概况和连接状态，不含账号、IP 或代理地址。"
		}).Style(s.Width(s.Fill), s.MaxLines(2), s.FontSize(13), s.TextColor(gold), s.NoShrink(true)).TooltipTruncated()
		ui.Row().Style(fullRow(9), s.NoShrink(true)).Children(func() {
			button("粘贴报告", dark, 39, 15, d.pasteReport, flex(), s.Padding(0, 5)).Disabled(v.running)
			iconButton("复制报告", copyIcon, dark, 39, 15, d.copyReport, flex(), s.Padding(0, 4)).
				Disabled(func() bool { return v.running.Get() || v.report.Get() == nil })
			ui.Show(v.running, func() {
				button("取消检测", plum, 39, 16, func() {
					if v.cancel != nil {
						v.cancel()
					}
				}, flex())
			}, func() {
				iconButton("开始检测", signalIcon, sun, 39, 16, d.detectNetwork, flex(), s.Padding(0, 6)).Disabled(func() bool { return v.mode.Get() < 0 })
			})
		})
	})
}

func (v *networkView) renderReport(r *networkReport) {
	last := r.last()
	icon, tint, title := tickIcon, jade, "网关连接正常"
	if r.switched() {
		title = "已切换线路，连接正常"
	} else if !r.passed() {
		icon, tint, title = warningIcon, peach, stageNames[last.Stage]+" · "+stepOutcome(last.Problem, last.Status)
	}
	ui.Row().Style(fullRow(7), s.NoShrink(true)).Children(func() {
		glyph(icon, 19, tint)
		ui.Text(title).Style(heading(17), s.TextColor(tint), flex()).TooltipTruncated()
		ui.Show(v.pasted, func() { ui.Text("粘贴的报告").Style(s.TextColor(blue), s.FontSize(13)) })
		ui.Text(fmt.Sprintf("%.2f 秒", float64(r.MS)/1000)).Style(s.FontSize(14), s.TextColor(gold))
	})
	if !r.passed() {
		ui.Text(advice(last.Problem, last.Status)).Style(s.Width(s.Fill), s.TextColor(soft), s.FontSize(13), s.NoShrink(true))
	}
	divider()
	scrollBody(8, func() {
		build := fmt.Sprintf("助手 %s   ·   %s %s   %s   %d 核", r.App, r.Platform, r.OS, r.Arch, r.Cores)
		ui.Text(build).Style(s.FontSize(14), s.Width(s.Fill)).Selectable()
		ui.Text(fmt.Sprintf("游戏 %s   ·   Web %s   ·   资源 %s", r.Package, r.Web, r.Resource)).Style(s.Width(s.Fill), s.FontSize(14), s.TextColor(soft)).Selectable()
		ui.Text(fmt.Sprintf("%s   ·   缓存%s", r.pathLabel(), r.Cache)).Style(s.Width(s.Fill), s.FontSize(14), s.TextColor(soft))
		ui.Row().Style(fullRow(12)).Children(func() {
			for _, item := range [][2]string{{"DNS", r.DNS}, {"TCP", r.TCP}, {"TLS", r.TLS}} {
				color := soft
				switch item[1] {
				case "通过":
					color = jade
				case "失败":
					color = peach
				case "部分失败":
					color = gold
				}
				ui.Text(item[0]+" "+item[1]).Style(flex(), s.FontSize(14), s.TextColor(color))
			}
		})
		divider()
		seen := map[majsoul.NetworkStage]int{}
		for _, step := range r.Steps {
			seen[step.Stage]++
			name := stageNames[step.Stage]
			if i := seen[step.Stage]; i > 1 {
				name += fmt.Sprintf(" · 第 %d 次", i)
			}
			ui.Row().Style(fullRow(6)).Children(func() {
				color := jade
				if step.Problem != "" {
					color = peach
					if r.passed() {
						color = gold
					}
				}
				ui.Text(name).Style(flex(), s.FontSize(14))
				ui.Text(fmt.Sprintf("%d ms", step.MS)).Style(s.FontSize(13), s.TextColor(soft))
				ui.Text(stepOutcome(step.Problem, step.Status)).Style(s.Width(126), s.FontSize(14), s.TextColor(color), s.TextAlign(s.End))
			})
		}
		ui.Text("SDK "+r.SDK+"   ·   "+r.Go).Style(s.FontSize(12), s.TextColor(soft), s.Width(s.Fill)).Selectable()
	})
}

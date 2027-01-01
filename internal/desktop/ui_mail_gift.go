package desktop

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	homeReads = "revive,month,mail"
	// Decorative chest from the pinned local gallery. It does not describe
	// the contents of a letter and is never fetched by the home screen.
	mailChestPicture = 309110
)

type giftBadge struct {
	count              int
	claimed, uncertain bool
	message            string
}

func (v mailSummary) badge(now time.Time) giftBadge {
	if v.uncertain {
		return giftBadge{uncertain: true, message: "有附件领取结果待核对，请查看游戏邮箱"}
	}
	n := len(v.availableAt(now))
	switch {
	case n > 0:
		return giftBadge{count: n, message: fmt.Sprintf("%d 封邮件有附件待领", n)}
	case v.taken && len(v.Pending) == 0:
		return giftBadge{claimed: true, message: "附件已领取"}
	default:
		return giftBadge{message: "暂无可领附件"}
	}
}

func (d *desk) giftStatus() giftBadge {
	if d.loading[keyMail].Get() {
		return giftBadge{message: "正在查询邮件"}
	}
	result := d.results[keyMail].Get()
	if result == nil {
		return giftBadge{message: "点击查询邮件附件"}
	}
	box, ok := result.Data.(mailSummary)
	if result.Error != "" || !ok {
		return giftBadge{message: "邮件查询失败，点击查看"}
	}
	now := d.clock.Get()
	if !currentReviveDay(result.Checked, now) {
		return giftBadge{message: "点击刷新邮件"}
	}
	return box.badge(now)
}

func (d *desk) mailGift(l layout) {
	const label = "邮件礼包"
	width, height := l.width(44, 52, 138), l.width(44, 52, 51)
	hint := func() string {
		return label + " · " + d.giftStatus().message + "\n点击查看，不会领取"
	}
	ui.ButtonBase().Label(label).Description(hint).Tooltip(hint).
		OnClick(func() { d.openTool(keyMail) }).
		Style(s.Width(width), s.Height(height), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center), s.Gap(5)).
		Draw(frame(plum)).Children(func() {
		ui.DynamicOn(d.gallery.ready.Get, func(_ bool) {
			pic := d.gallery.image(mailChestPicture)
			if pic != nil {
				side := height - 8
				ui.Image(pic).Fit(ui.Contain).Style(s.Width(side), s.Height(side), s.Radius(7), s.Overflow(s.Clip), s.NoShrink(true)).IgnoreInput(true)
			}
			if !l.medium {
				ui.Text(label).Style(heading(17), s.TextColor(cream))
				return
			}
			caption := s.Of(s.Align(s.Center))
			if pic != nil {
				caption = s.Of(caption, s.Position(s.Absolute), s.Bottom(3), s.Left(4), s.Right(4), s.Radius(4), s.Background(ink.Alpha(.86)))
			}
			ui.Box().Style(caption).IgnoreInput(true).Children(func() {
				ui.Text("礼包").Style(heading(12), s.TextColor(gold))
			})
		})
		ui.DynamicOn(d.giftStatus, func(b giftBadge) {
			if b.count == 0 && !b.claimed && !b.uncertain {
				return
			}
			tint := s.Hex("#c32c3f")
			if b.claimed {
				tint = s.Hex("#16715e")
			} else if b.uncertain {
				tint = s.Hex("#904b12")
			}
			size := l.width(18, 20, 22)
			ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Top(-4), s.Right(-3),
				s.MinWidth(size), s.Height(size), s.Padding(0, 3), s.Align(s.Center), s.Justify(s.Center),
				s.Background(tint), s.BorderColor(gold), s.BorderWidth(1.4), s.Radius(size/2)).Children(func() {
				if b.claimed {
					glyph(tickIcon, size*.65, cream)
					return
				}
				count := fmt.Sprint(b.count)
				if b.uncertain {
					count = "?"
				} else if b.count > 99 {
					count = "99+"
				}
				ui.Text(count).Style(s.FontSize(l.width(11, 12, 14)), s.FontWeight(s.Bold), s.TextColor(cream), s.SingleLine(true))
			})
		})
	})
}

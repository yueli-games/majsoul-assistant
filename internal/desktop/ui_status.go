package desktop

import (
	"errors"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func facts(l layout, icon int, summary string, values []stat, note string) {
	gap := float32(13)
	if len(values) > 4 {
		gap = l.height(5, 10)
	}
	scrollBody(gap, func() {
		ui.Row().Style(fullRow(14), s.Justify(s.Center), s.Padding(l.height(3, 16), 5)).Children(func() {
			if summary == rewardClaimed {
				claimedSeal(l)
			} else {
				sprite(icon, l.height(60, 83))
			}
			ui.Text(summary).Style(s.Font(displayFace), s.FontSize(l.width(19, 23, 27)), s.FontWeight(s.Bold), s.TextColor(gold))
		})
		for _, value := range values {
			ui.Row().Style(fullRow(7), s.Padding(4, 10, 11), s.BorderWidth(0, 0, 1, 0), s.BorderColor(rule)).Children(func() {
				ui.Text(value.label).Style(s.FontSize(l.width(13, 15, 16)), s.TextColor(soft))
				ui.Text(value.value).Style(flex(), s.FontSize(l.width(14, 16, 17)), s.TextAlign(s.End))
			})
		}
		paragraph(note)
	})
}

func (v coinInfo) message(buy bool) (string, string) {
	state := v.describe()
	switch {
	case v.Claimed:
		return state.detail, "复活币每天可领一次。"
	case !v.GameKnown || v.Playing:
		return state.detail, "请确认对局已结束，再点右上角「刷新」。"
	case !v.BalanceKnown || verifiedRank(v.Four, v.Three) == 0:
		return state.detail, "点右上角「刷新」核对资料。核实前不会购买礼物或领取复活币。"
	case !v.canPlan():
		return state.detail, "仅最高段位为雀豪的账号支持自动领取。"
	case buy && v.Balance >= greenPrice:
		spend, err := v.purchasePreview()
		switch {
		case errors.Is(err, errGiftLimit):
			return "今日额度不足", "即使用完今日额度，余额仍有至少 18,000 铜币。本次不会购买礼物。"
		case errors.Is(err, errAllowanceUnknown):
			return "剩余额度待核实", "执行前会核对今日剩余额度与库存。若无法降到 18,000 铜币以下，不会购买。"
		case err != nil:
			return "暂停购买礼物", err.Error()
		case spend > 0:
			return "待核对库存", "按当前余额和额度，预计花费 " + formatCoins(spend) + " 铜币。回首页点「立即执行」时会重新核对额度和库存。"
		}
	case !state.eligible:
		return state.detail, "余额低于 18,000 铜币才能领取。可在设置中开启自动购买礼物。"
	}
	return "可直接领取", "回首页点「立即执行」领取复活币。"
}

func (d *desk) coinView(l layout, v coinInfo) {
	title, note := v.message(d.settings.Get().AutoBuyGifts)
	values := []stat{{"铜币余额", balanceText(v.Balance, v.BalanceKnown)}, {"四麻段位", levelLabel(v.Four)}, {"三麻段位", levelLabel(v.Three)}}
	facts(l, coinIcon, title, values, note)
}

func (v ticketInfo) label() string {
	switch {
	case !v.Active && v.Expires != 0:
		return "已到期"
	case !v.Active:
		return "无月卡"
	case v.Claimed:
		return rewardClaimed
	default:
		return "待领"
	}
}

func (d *desk) ticketView(l layout, v ticketInfo) {
	pref := "关闭"
	if d.settings.Get().MonthTicket {
		pref = "开启"
	}
	values := []stat{{"顺领月卡", pref}}
	if v.Expires != 0 {
		values = append(values, stat{"到期时间（本地）", localDate(v.Expires)})
	}
	note := "开运御守每日奖励按北京时间 05:00 重置。助手不会购买或续费月卡。"
	if !v.Active {
		note = "执行时会自动跳过月卡，不影响领取复活币。助手不会购买或续费月卡。"
	}
	facts(l, jadeIcon, v.label(), values, note)
}

func friendView(l layout, v friendsInfo) {
	values := []stat{{"友人数量", fmt.Sprintf("%d / %d", v.Total, v.Limit)}, {"对局中", fmt.Sprint(v.Playing)},
		{"离线", fmt.Sprint(v.Known - v.Online)}, {"状态未知", fmt.Sprint(v.Total - v.Known)}}
	facts(l, friendsIcon, fmt.Sprintf("%d 位友人在线", v.Online), values, "这里只显示汇总数量，不保存友人名单或对局编号。")
}

func (d *desk) mailView(l layout, v mailSummary) {
	rows := v.availableAt(d.clock.Get())
	hint := "收到新邮件后，点「刷新」查看附件。"
	switch {
	case v.uncertain:
		hint = "请到游戏邮箱核对，助手不会重发未确认的领取请求。"
	case d.settings.Get().MailAttachments:
		hint = "已开启自动领取。手动和定时执行都保留原邮件。"
	case len(rows) > 0:
		hint = "在设置中开启「自动领取邮件附件」后，回首页执行。"
	}
	stats(l, stat{"邮件", fmt.Sprint(v.Count)}, stat{"有待领附件", fmt.Sprint(len(rows))})
	if len(rows) == 0 {
		status := "没有待领附件"
		if v.uncertain {
			status = "领取结果待核对"
		} else if v.taken && len(v.Pending) == 0 {
			status = "邮件附件已领取"
		}
		emptyTool(mailIcon, status, hint)
		return
	}
	scrollBody(0, func() {
		tableRow(l, true, func() {
			column("收件时间", 2, gold)
			column("附件栏", .7, gold)
			column("到期时间", 2, gold)
		})
		for _, a := range rows {
			tableRow(l, false, func() {
				column(localDate(a.Created), 2, cream)
				column(fmt.Sprint(a.Slots), .7, gold)
				column(localDate(a.Expires), 2, cream)
			})
		}
	})
	paragraph(hint)
}

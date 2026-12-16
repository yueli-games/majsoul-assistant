package desktop

import (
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

type revivePreview struct {
	brief, detail, note string
	plan                giftTotals
}

func previewRevive(claimed, playing bool, rank, balance int, s Settings, shop *shopInfo) revivePreview {
	state := describeRevive(claimed, playing, rank, balance)
	base := revivePreview{brief: state.brief, detail: state.detail, note: "最高段位为雀豪、今日未领且余额低于 18,000 铜币时可直接领取。"}
	policy := s.gifts()
	if claimed || playing || rank != 4 || !policy.enabled() {
		return base
	}
	var plan purchasePlan
	var err error
	if shop == nil {
		plan, err = policy.estimate(balance)
	} else {
		plan, err = policy.plan(balance, shop.stock)
	}
	switch err {
	case errBlueRemainder:
		return revivePreview{brief: "需绿礼物", detail: "只买蓝色礼物无法领取", note: fmt.Sprintf("只买蓝色礼物仍会剩 %s 铜币，需低于 18,000 才能领。可在设置里勾选绿色礼物。", formatCoins(balance%bluePrice))}
	case errGiftStock:
		return revivePreview{brief: "库存不足", detail: "礼物库存不足", note: "已勾选的礼物不够，定时任务不会下单。可在杂货屋查看各款余量。"}
	}
	if plan.count() == 0 {
		return base
	}
	note := "按当前货架试算。定时执行前会复查库存，库存不足不买。"
	if shop == nil {
		note = "按库存充足试算。可在「杂货屋」核对余量。"
	}
	label := fmt.Sprintf("先买%d件", plan.count())
	if !s.Enabled {
		note = "定时未启用。" + note
		label = fmt.Sprintf("可买%d件", plan.count())
	}
	return revivePreview{brief: label, detail: "买礼物后可领复活币", note: note, plan: plan.giftTotals}
}

func (d *desk) coinView(l layout, v coinInfo) {
	ui.DynamicOn(func() revivePreview {
		return previewRevive(v.Claimed, v.playing, max(v.Four.tier(), v.Three.tier()), v.Balance, d.settings.Get(), d.currentShop(v.Balance, d.clock.Get()))
	}, func(preview revivePreview) {
		values := []stat{{"铜币余额", formatCoins(v.Balance)}}
		if plan := preview.plan; plan.count() > 0 {
			values = append(values,
				stat{plan.summary(), "− " + formatCoins(v.Balance-plan.after)},
				stat{"购买后余额", formatCoins(plan.after)},
				stat{"领取后余额", formatCoins(plan.after + amount)},
				stat{"段位", "四麻 " + levelLabel(v.Four) + "  ·  三麻 " + levelLabel(v.Three)})
		} else {
			values = append(values, stat{"四麻段位", levelLabel(v.Four)}, stat{"三麻段位", levelLabel(v.Three)})
		}
		facts(l, coinIcon, preview.detail, values, preview.note)
	})
}

func (d *desk) ticketView(l layout, v ticketInfo) {
	state := "无有效月卡"
	if v.Active && v.Claimed {
		state = rewardClaimed
	} else if v.Active {
		state = "今日待领"
	}
	pref := "关闭"
	settings := d.settings.Get()
	if settings.MonthTicket && settings.Enabled {
		pref = "开启"
	} else if settings.MonthTicket {
		pref = "定时未启用"
	}
	values := []stat{{"定时顺领", pref}}
	if v.Expires != 0 {
		values = append(values, stat{"到期时间（本地）", localDate(v.Expires)})
	}
	facts(l, jadeIcon, state, values, "开运御守每日奖励按北京时间 05:00 重置。助手不会购买或续费月卡。")
}

func friendView(l layout, v friendsInfo) {
	values := []stat{{"友人数量", fmt.Sprintf("%d / %d", v.Total, v.Limit)}, {"对局中", fmt.Sprint(v.Playing)},
		{"离线", fmt.Sprint(v.Known - v.Online)}, {"状态未知", fmt.Sprint(v.Total - v.Known)}}
	facts(l, friendsIcon, fmt.Sprintf("%d 位友人在线", v.Online), values, "这里只显示汇总数量，不保存友人名单或对局编号。")
}

func mailView(l layout, v mailSummary) {
	stats(l, stat{"邮件", fmt.Sprint(v.Count)}, stat{"有待领附件", fmt.Sprint(len(v.Pending))})
	if len(v.Pending) == 0 {
		emptyTool(mailIcon, "没有待领附件", "这里只统计附件，不展示邮件正文。")
		return
	}
	scrollBody(0, func() {
		tableRow(l, true, func() {
			column("收件时间", 2, gold)
			column("附件栏", .7, gold)
			column("到期时间", 2, gold)
		})
		for _, a := range v.Pending {
			tableRow(l, false, func() {
				column(localDate(a.Created), 2, cream)
				column(fmt.Sprint(a.Slots), .7, gold)
				column(localDate(a.Expires), 2, cream)
			})
		}
	})
	paragraph("按到期时间排序，未注明时间的排在最后。请在游戏中领取附件。")
}

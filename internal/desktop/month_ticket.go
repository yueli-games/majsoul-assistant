package desktop

import (
	"context"
	"errors"
	"fmt"
)

type monthTicket struct {
	id, expires, last, now uint64
}

// The account-scoped read supplies a validity window. Automatic collection
// also checks the product identifier before requesting a reward.
func (t monthTicket) active() bool { return t.now != 0 && t.expires > t.now }

// The international Chinese client resets this reward at 21:00 UTC (05:00 UTC+8).
// Use server time instead of the machine's wall clock or time zone.
func rewardDay(unix uint64) uint64 { return (unix + 3*3600) / 86400 }

func (t monthTicket) claimed() bool {
	return t.last != 0 && rewardDay(t.last) == rewardDay(t.now)
}

type lobbyCall func(context.Context, string, []byte) (Fields, error)

func fetchMonthTicket(ctx context.Context, rpc lobbyCall) (monthTicket, error) {
	r, err := rpc(ctx, "Lobby.fetchMonthTicketInfo", nil)
	if err != nil {
		return monthTicket{}, err
	}
	if len(r[1]) == 0 {
		return monthTicket{}, nil
	}
	f, err := r.nested(1)
	if err != nil || f.numbers(1, 2, 3) != nil {
		return monthTicket{}, errors.New("月卡回执格式有变化")
	}
	t := monthTicket{id: f.num(1), expires: f.num(2), last: f.num(3)}
	if t.expires == 0 && t.last == 0 {
		return t, nil
	}
	if t.expires == 0 {
		return t, errors.New("月卡有领取记录，但缺少到期时间")
	}
	r, err = rpc(ctx, "Lobby.fetchServerTime", nil)
	if err != nil {
		return t, err
	}
	if r.numbers(1) != nil || r.num(1) == 0 {
		return t, errors.New("无法确认月卡的服务器时间")
	}
	t.now = r.num(1)
	if t.last > t.now {
		return t, errors.New("月卡领取时间晚于服务器时间")
	}
	return t, nil
}

func claimMonthTicket(ctx context.Context, rpc lobbyCall, beforeWrite func() error) (string, bool, error) {
	before, err := fetchMonthTicket(ctx, rpc)
	if err != nil {
		return "", false, fmt.Errorf("月卡状态读取失败：%w", err)
	}
	if !before.active() {
		return "无有效月卡", false, nil
	}
	if before.claimed() {
		return "月卡今天已领", false, nil
	}
	if before.id == 0 {
		return "", false, errors.New("缺少月卡商品编号，未发送领取请求")
	}
	if beforeWrite != nil {
		if err = beforeWrite(); err != nil {
			return "", false, err
		}
	}
	// ReqCommon on the international Chinese client: no product or order payload.
	r, err := rpc(ctx, "Lobby.payMonthTicket", nil)
	if err != nil {
		return "", false, fmt.Errorf("月卡领取未确认，不重发：%w", err)
	}
	after, err := fetchMonthTicket(ctx, rpc)
	if err != nil {
		return "", false, fmt.Errorf("月卡领取后未能核验，不重发：%w", err)
	}
	if r.numbers(2, 3) != nil || r.num(2) == 0 || r.num(3) == 0 || after.id != before.id || after.expires != before.expires || after.last <= before.last || !after.claimed() {
		return "", false, errors.New("月卡领取回执与服务器状态不符，不重发")
	}
	return fmt.Sprintf("月卡已领 %d 辉玉", r.num(3)), true, nil
}

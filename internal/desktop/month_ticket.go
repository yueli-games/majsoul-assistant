package desktop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/lq"
)

type ticketReader interface {
	MonthTicket(context.Context) (majsoul.MonthTicket, error)
	ServerTime(context.Context) (time.Time, error)
}

// The four reviewed mall/month_ticket entries all award 60 jade per day.
// The product ID in the status reply is unrelated to this resource ID.
const (
	monthJadeID    = 100001
	monthDailyJade = 60
)

type ticketClaim struct {
	paid, crossedReset bool
}

// A missing ticket needs no clock lookup. Otherwise use the same server
// clock for the tool display and for deciding whether to claim.
func fetchMonthTicket(ctx context.Context, c ticketReader) (majsoul.MonthTicket, time.Time, error) {
	t, err := c.MonthTicket(ctx)
	if err != nil || t.ExpiresAt.IsZero() {
		return t, time.Time{}, gameError(err)
	}
	now, err := c.ServerTime(ctx)
	if err != nil {
		return t, time.Time{}, gameError(err)
	}
	if now.IsZero() || t.LastClaimedAt.After(now) {
		return t, now, errors.New("无法核实月卡领取时间和服务器时间")
	}
	return t, now, nil
}

func claimMonthTicket(ctx context.Context, c ticketReader, pay func(context.Context) (*lq.ResPayMonthTicket, error), beforeWrite func() error, observe func(ticketInfo)) (string, ticketClaim, error) {
	before, now, err := fetchMonthTicket(ctx, c)
	if err != nil {
		return "", ticketClaim{}, fmt.Errorf("月卡状态读取失败：%w", err)
	}
	status := ticketStatus(before, now)
	if !status.Active || status.Claimed {
		if observe != nil {
			observe(status)
		}
		// The month card already has its own status on the home screen.
		// No pass is an ordinary skip, not part of the coin result.
		if !status.Active {
			return "", ticketClaim{}, nil
		}
		return "月卡今天已领", ticketClaim{}, nil
	}
	if beforeWrite != nil {
		if err = beforeWrite(); err != nil {
			return "", ticketClaim{}, err
		}
	}
	receipt, err := pay(ctx)
	if err != nil {
		return "", ticketClaim{}, fmt.Errorf("月卡领取未确认，不重发：%w", gameError(err))
	}
	after, checked, err := fetchMonthTicket(ctx, c)
	if err != nil {
		return "", ticketClaim{}, fmt.Errorf("月卡领取后未能核验，不重发：%w", err)
	}
	// payMonthTicket takes an empty request. The status response can omit
	// the product ID, so only compare IDs when both reads supplied one.
	idConflict := before.ID != 0 && after.ID != 0 && before.ID != after.ID
	if receipt.GetResourceId() != monthJadeID || receipt.GetResourceCount() != monthDailyJade ||
		idConflict || !after.ExpiresAt.Equal(before.ExpiresAt) ||
		checked.Before(now) || checked.Sub(now) > rewardTimeout ||
		!after.LastClaimedAt.After(before.LastClaimedAt) || after.LastClaimedAt.Before(now) ||
		after.LastClaimedAt.After(checked) || !after.ActiveAt(after.LastClaimedAt) {
		return "", ticketClaim{}, errors.New("月卡奖励或领取时间未核实，已停止，请在游戏内核对")
	}
	if observe != nil {
		observe(ticketStatus(after, checked))
	}
	claim := ticketClaim{paid: true, crossedReset: !majsoul.SameGameDay(now, checked)}
	text := fmt.Sprintf("月卡已领 %d 辉玉", receipt.GetResourceCount())
	if claim.crossedReset {
		if !after.ClaimedOn(checked) {
			text = "上个游戏日" + text
		}
		text += " · 已跨过每日重置时间，请刷新后再执行"
	}
	return text, claim, nil
}

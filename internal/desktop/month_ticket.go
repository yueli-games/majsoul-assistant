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

func claimMonthTicket(ctx context.Context, c ticketReader, pay func(context.Context) (*lq.ResPayMonthTicket, error), beforeWrite func() error, observe func(ticketInfo)) (string, bool, error) {
	before, now, err := fetchMonthTicket(ctx, c)
	if err != nil {
		return "", false, fmt.Errorf("月卡状态读取失败：%w", err)
	}
	status := ticketStatus(before, now)
	if !status.Active || status.Claimed {
		if observe != nil {
			observe(status)
		}
		// The month card already has its own status on the home screen.
		// No pass is an ordinary skip, not part of the coin result.
		if !status.Active {
			return "", false, nil
		}
		return "月卡今天已领", false, nil
	}
	if before.ID == 0 {
		return "", false, errors.New("缺少月卡商品编号，未发送领取请求")
	}
	if beforeWrite != nil {
		if err = beforeWrite(); err != nil {
			return "", false, err
		}
	}
	receipt, err := pay(ctx)
	if err != nil {
		return "", false, fmt.Errorf("月卡领取未确认，不重发：%w", gameError(err))
	}
	after, checked, err := fetchMonthTicket(ctx, c)
	if err != nil {
		return "", false, fmt.Errorf("月卡领取后未能核验，不重发：%w", err)
	}
	if receipt.GetResourceId() == 0 || receipt.GetResourceCount() == 0 ||
		after.ID != before.ID || !after.ExpiresAt.Equal(before.ExpiresAt) ||
		!after.LastClaimedAt.After(before.LastClaimedAt) || !after.ClaimedOn(checked) {
		return "", false, errors.New("月卡领取回执与服务器状态不符，不重发")
	}
	if observe != nil {
		observe(ticketStatus(after, checked))
	}
	return fmt.Sprintf("月卡已领 %d 辉玉", receipt.GetResourceCount()), true, nil
}

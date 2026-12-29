package desktop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/lobby"
	"github.com/yueli-games/majsoul-go/lq"
)

// A single order belongs to one account, connection and game-day budget.
type giftOrder struct {
	plan      rewardPlan
	client    rewardClient
	inventory lobby.InventoryActions
	budget    *giftBudget
}

func (p rewardPlan) buyGifts(ctx context.Context, c rewardClient, inventory lobby.InventoryActions, s Snapshot) (Snapshot, int, error) {
	now, err := c.ServerTime(ctx)
	if err != nil {
		return s, 0, gameError(err)
	}
	budget, err := p.manager.giftBudget(s.accountID, now)
	if err != nil {
		return s, 0, err
	}
	spend, err := giftSpend(s.balance(), giftDailyLimit-budget.Spent)
	if err != nil || spend == 0 {
		return s, 0, err
	}
	// Do not start a multi-item order whose execution window can straddle
	// the daily reset. A lost receipt must belong to exactly one budget.
	if deadline, ok := ctx.Deadline(); ok && !majsoul.SameGameDay(now, now.Add(min(time.Until(deadline), rewardTimeout))) {
		return s, 0, errors.New("礼物额度即将重置，请在北京时间 05:00 后再执行")
	}
	if err := c.verifyShop(ctx); err != nil {
		return s, 0, fmt.Errorf("未购买：%w", err)
	}
	stockNow := func() (majsoul.Shop, error) {
		shop, err := c.Shop(ctx)
		return shop, gameError(err)
	}
	order := giftOrder{plan: p, client: c, inventory: inventory, budget: budget}
	return lowerBalance(s, spend, stockNow, func(g gift, current Snapshot) (Snapshot, error) {
		return order.buyOne(ctx, g, current)
	})
}

func (order giftOrder) buyOne(ctx context.Context, g gift, current Snapshot) (Snapshot, error) {
	c, p, budget := order.client, order.plan, order.budget
	if err := c.CheckWriteVersion(ctx); err != nil {
		return Snapshot{}, gameError(err)
	}
	now, err := c.ServerTime(ctx)
	if err != nil {
		return Snapshot{}, gameError(err)
	}
	if err := p.checkWallet(c, current); err != nil {
		return Snapshot{}, err
	}
	if err := budget.reserve(g.Price, now); err != nil {
		return Snapshot{}, err
	}
	// Pausing a task does not wait for the account lock. Recheck after
	// the potentially slow fsync, before transferring control to the SDK.
	if err := p.beforeWrite(); err != nil {
		return Snapshot{}, errors.Join(err, budget.cancelUnsent())
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, errors.Join(gameError(err), budget.cancelUnsent())
	}
	guard := majsoul.WithExpectedWallet(ctx, current.wallet)
	if _, err := order.inventory.BuyFromZHP(guard, &lq.ReqBuyFromZHP{GoodsId: uint32(g.ID), Count: 1}); err != nil {
		if errors.Is(err, majsoul.ErrWalletChanged) {
			return Snapshot{}, errors.Join(budget.cancelUnsent(), p.changedBeforeDispatch(c, current))
		}
		return Snapshot{}, fmt.Errorf("购买结果未确认，不重发：%w", gameError(err))
	}
	next, err := verifyAfterWrite(ctx, c, current)
	if err != nil {
		return Snapshot{}, fmt.Errorf("买礼物后未能查账，不再操作：%w", err)
	}
	if !next.wallet.Known {
		return Snapshot{}, errors.Join(errBalanceUnknown, p.observe(next))
	}
	if err := budget.confirm(current.balance(), next.balance()); err != nil {
		return Snapshot{}, errors.Join(err, p.observe(next))
	}
	if err := p.observe(next); err != nil {
		return Snapshot{}, fmt.Errorf("本件已花费 %s 铜币，已停止后续操作：%w", formatCoins(g.Price), err)
	}
	return next, nil
}

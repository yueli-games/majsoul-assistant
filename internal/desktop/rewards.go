package desktop

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lobby"
	"github.com/yueli-games/majsoul-go/lq"
)

// SHA-256 of the reviewed zhp_goods.lua asset alone (24 goods, 0.16.306).
const shopHash = "27289fd5a0fcdb5c1afe2e2a48c9190bce9870b15525e9f0ffad2bc08059bd10"
const amount = 18000
const rewardTimeout = 110 * time.Second

func verifyShop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	hash, err := majsoul.DXTShopHash(ctx)
	if err != nil {
		return gameError(err)
	}
	if hash != shopHash {
		return gameError(majsoul.ErrShop)
	}
	return nil
}

type rewardClient interface {
	CheckWriteVersion(context.Context) error
	profileReader
	ticketReader
	ReviveCoin(context.Context) (majsoul.ReviveCoin, error)
	Shop(context.Context) (majsoul.Shop, error)
	Queries() lobby.Queries
	Actions(...string) (lobby.Actions, error)
}

// After a write the balance notification may follow its receipt. Check the
// claim and game first, then read the latest balance on this same connection.
// Never retry the transaction or infer a debit from the requested price.
func verifyAfterWrite(ctx context.Context, c rewardClient, previous Snapshot) (Snapshot, error) {
	s, err := fetchRewardState(ctx, c, previous)
	if err != nil {
		return Snapshot{}, err
	}
	return fetchOwnAccount(ctx, c, s)
}

func fetchRewardState(ctx context.Context, c rewardClient, s Snapshot) (Snapshot, error) {
	revive, err := c.ReviveCoin(ctx)
	if err != nil {
		return Snapshot{}, gameError(err)
	}
	state, err := c.Queries().Server.FetchGamingInfo(ctx)
	if err != nil {
		return Snapshot{}, gameError(err)
	}
	s.Claimed = revive.Claimed
	s.Playing = state.GetGameInfo().GetGameUuid() != ""
	return s, nil
}

func rewardStatus(s Snapshot) string {
	state := "未领取"
	if s.Claimed {
		state = "已领取"
	}
	return "余额 " + strconv.Itoa(s.Balance) + " 铜币 · 今天" + state
}

type rewardPlan struct {
	manager       Manager
	buy, month    bool
	observeTicket func(ticketInfo)
	beforeWrite   func() error
	observe       func(Snapshot)
	checkShop     func(context.Context) error
}

func (m Manager) rewards(s Settings, beforeWrite func() error, observe func(Snapshot)) rewardPlan {
	return rewardPlan{manager: m, buy: s.AutoBuyGifts, month: s.MonthTicket,
		beforeWrite: beforeWrite, observe: observe, checkShop: verifyShop}
}

// Only an explicit execution or a due scheduler task may acquire actions.
func (p rewardPlan) run(ctx context.Context, c rewardClient, s Snapshot) (string, error) {
	if s.Playing {
		return "", errors.New("账号有未结束的对局，未操作")
	}
	// Recheck a parked connection before each write, ahead of the budget
	// reservation. Keep the local settings check immediately before sending.
	check := p.beforeWrite
	p.beforeWrite = func() error {
		if err := c.CheckWriteVersion(ctx); err != nil {
			return gameError(err)
		}
		return check()
	}
	permissions := []string{catalog.GainReviveCoin}
	if p.buy {
		permissions = append(permissions, catalog.BuyFromZHP)
	}
	if p.month {
		permissions = append(permissions, catalog.PayMonthTicket)
	}
	actions, err := c.Actions(permissions...)
	if err != nil {
		return "", gameError(err)
	}
	var monthText string
	if p.month {
		var paid bool
		monthText, paid, err = claimMonthTicket(ctx, c, actions.Rewards.PayMonthTicket, p.beforeWrite, p.observeTicket)
		if err != nil {
			return "", err
		}
		if paid {
			s, err = verifyAfterWrite(ctx, c, s)
			if err != nil {
				return monthText, fmt.Errorf("月卡已领，余额核对失败，停止后续操作：%w", err)
			}
			p.observe(s)
		}
	}
	text, err := p.claimCoins(ctx, c, actions, s)
	if monthText == "" {
		return text, err
	}
	if text == "" {
		return monthText, err
	}
	return monthText + " · " + text, err
}

func (p rewardPlan) claimCoins(ctx context.Context, c rewardClient, actions lobby.Actions, s Snapshot) (string, error) {
	if s.Playing {
		return "", errors.New("账号有未结束的对局，停止后续操作")
	}
	if s.Claimed {
		return "复活币今天已领", nil
	}
	if s.Rank != 4 {
		return "", errors.New("当前不是雀豪，未操作")
	}
	before := s.Balance
	if !p.buy && before >= amount {
		return "余额需低于 18,000 铜币，可在设置中开启自动购买礼物", nil
	}
	if p.buy && before >= greenPrice {
		next, qty, err := p.buyGifts(ctx, c, actions.Inventory, s)
		if errors.Is(err, errGiftLimit) {
			return err.Error(), nil
		}
		if err != nil {
			if qty > 0 {
				return "", fmt.Errorf("礼物已花费 %s 铜币，未领取：%w", formatCoins(before-next.Balance), err)
			}
			return "", err
		}
		s = next
	}
	result, err := p.gainCoins(ctx, c, actions, s)
	if spent := before - s.Balance; spent > 0 {
		if result != "" {
			result += " · "
		}
		result += "礼物花费 " + formatCoins(spent) + " 铜币"
	}
	return result, err
}

func (p rewardPlan) gainCoins(ctx context.Context, c rewardClient, actions lobby.Actions, s Snapshot) (string, error) {
	if s.Balance >= amount || s.Claimed || s.Playing || s.Rank != 4 {
		return "", errors.New("当前状态不满足领取条件，未领取")
	}
	if err := p.beforeWrite(); err != nil {
		return "", err
	}
	if _, e := actions.Rewards.GainReviveCoin(ctx); e != nil {
		var rpc *majsoul.RPCError
		if errors.As(e, &rpc) && rpc.Method == catalog.GainReviveCoin {
			// These are definitive answers to gainReviveCoin, not lost receipts.
			switch rpc.Code {
			case 2001:
				s.Claimed = true
				p.observe(s)
				return "复活币今天已领", nil
			case 2002:
				return "复活币未领 · 请核对游戏内余额", nil
			}
			return "", fmt.Errorf("复活币领取失败（%d），请在游戏内查看", rpc.Code)
		}
		return "", fmt.Errorf("复活币领取结果未确认，请在游戏内核对：%w", gameError(e))
	}
	after, e := verifyAfterWrite(ctx, c, s)
	if e != nil {
		return "", fmt.Errorf("领取后未能查账，不重发：%w", e)
	}
	p.observe(after)
	if !after.Claimed || after.Balance-s.Balance != amount {
		return "", errors.New("领取后余额或状态不符，不重发")
	}
	return "已领取 18,000 铜币", nil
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
	spend, err := giftSpend(s.Balance, giftDailyLimit-budget.Spent)
	if err != nil || spend == 0 {
		return s, 0, err
	}
	// Do not start a multi-item order whose execution window can straddle
	// the daily reset. A lost receipt must belong to exactly one budget.
	if deadline, ok := ctx.Deadline(); ok && !majsoul.SameGameDay(now, now.Add(min(time.Until(deadline), rewardTimeout))) {
		return s, 0, errors.New("礼物额度即将重置，请在北京时间 05:00 后再执行")
	}
	if err := p.checkShop(ctx); err != nil {
		return s, 0, fmt.Errorf("未购买：%w", err)
	}
	stockNow := func() ([]stock, error) {
		shop, err := c.Shop(ctx)
		if err != nil {
			return nil, gameError(err)
		}
		_, available, err := checkedShelf(shop)
		return available, err
	}
	buyOne := func(g gift, current Snapshot) (Snapshot, error) {
		now, err := c.ServerTime(ctx)
		if err != nil {
			return Snapshot{}, gameError(err)
		}
		if err := p.beforeWrite(); err != nil {
			return Snapshot{}, err
		}
		if err := budget.reserve(g.Price, now); err != nil {
			return Snapshot{}, err
		}
		if _, err := inventory.BuyFromZHP(ctx, &lq.ReqBuyFromZHP{GoodsId: uint32(g.ID), Count: 1}); err != nil {
			return Snapshot{}, fmt.Errorf("购买结果未确认，不重发：%w", gameError(err))
		}
		next, err := verifyAfterWrite(ctx, c, current)
		if err != nil {
			return Snapshot{}, fmt.Errorf("买礼物后未能查账，不再操作：%w", err)
		}
		p.observe(next)
		if err := budget.confirm(current.Balance, next.Balance); err != nil {
			return Snapshot{}, err
		}
		return next, nil
	}
	return lowerBalance(s, spend, stockNow, buyOne)
}

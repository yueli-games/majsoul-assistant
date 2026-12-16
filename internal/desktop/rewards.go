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

// Verified the DXT zhp_goods table for 4.0.52 / 0.16.304 against catalog/goods.json.
const shopHash = "1c01a20b59d7a8585ccbf0455ed344804c80dd19"
const amount = 18000

func verifyShop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	hash, err := majsoul.DXTBundleHash(ctx)
	if err != nil {
		return gameError(err)
	}
	if hash != shopHash {
		return errors.New("商店配置有变化，无法核对价格和库存")
	}
	return nil
}

type rewardClient interface {
	profileReader
	ticketReader
	ReviveCoin(context.Context) (majsoul.ReviveCoin, error)
	Shop(context.Context) (majsoul.Shop, error)
	Queries() lobby.Queries
	Actions(...string) (lobby.Actions, error)
}

// Verify each write on the same connection. Never start a second login
// to recover a lost receipt or to continue a partially completed purchase.
func postWriteSnapshot(ctx context.Context, c rewardClient, previous Snapshot) (Snapshot, error) {
	s, err := fetchOwnAccount(ctx, c, previous)
	if err != nil {
		return Snapshot{}, err
	}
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
	gifts       giftPolicy
	month       bool
	beforeWrite func() error
	observe     func(Snapshot)
	checkShop   func(context.Context) error
}

// Only the scheduler calls run. The status command returns before acquiring
// an action handle, even when automatic purchases are enabled.
func (p rewardPlan) run(ctx context.Context, c rewardClient, s Snapshot) (string, error) {
	if s.Playing {
		return "", errors.New("账号有未结束的对局，未操作")
	}
	permissions := []string{catalog.GainReviveCoin}
	if p.gifts.enabled() {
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
		monthText, paid, err = claimMonthTicket(ctx, c, actions.Rewards.PayMonthTicket, p.beforeWrite)
		if err != nil {
			return "", err
		}
		if paid {
			s, err = postWriteSnapshot(ctx, c, s)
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
	name := ""
	if !p.gifts.enabled() && before >= amount {
		return "余额达到门槛，未启用购买礼物", nil
	}
	if p.gifts.needsGreen(before) {
		return errBlueRemainder.Error(), nil
	}
	if p.gifts.canBuy(before) {
		if err := p.checkShop(ctx); err != nil {
			return "", fmt.Errorf("未购买：%w", err)
		}
		next, qty, err := p.buyGifts(ctx, c, actions.Inventory, s)
		if err != nil {
			if qty > 0 {
				return "", fmt.Errorf("已核对买了 %d 件，未领取：%w", qty, err)
			}
			return "", err
		}
		s = next
		name = fmt.Sprintf("（先购买 %d 件礼物，花费 %s 铜币）", qty, formatCoins(before-s.Balance))
	}
	if s.Balance >= amount || s.Claimed || s.Playing || s.Rank != 4 {
		return "", errors.New("当前状态不满足领取条件，未领取")
	}
	if err := p.beforeWrite(); err != nil {
		return "", err
	}
	if _, e := actions.Rewards.GainReviveCoin(ctx); e != nil {
		return "", fmt.Errorf("领取未确认，不重发：%w", gameError(e))
	}
	after, e := postWriteSnapshot(ctx, c, s)
	if e != nil {
		return "", fmt.Errorf("领取后未能查账，不重发：%w", e)
	}
	p.observe(after)
	if !after.Claimed || after.Balance-s.Balance != amount {
		return "", errors.New("领取后余额或状态不符，不重发")
	}
	return fmt.Sprintf("已领取 18,000 铜币%s，余额 %d → %d", name, before, after.Balance), nil
}

func (p rewardPlan) buyGifts(ctx context.Context, c rewardClient, inventory lobby.InventoryActions, s Snapshot) (Snapshot, int, error) {
	stockNow := func() ([]stock, error) {
		shop, err := c.Shop(ctx)
		if err != nil {
			return nil, gameError(err)
		}
		_, available, err := checkedShelf(shop)
		return available, err
	}
	buyOne := func(g gift) (Snapshot, error) {
		if err := p.beforeWrite(); err != nil {
			return Snapshot{}, err
		}
		if _, err := inventory.BuyFromZHP(ctx, &lq.ReqBuyFromZHP{GoodsId: uint32(g.ID), Count: 1}); err != nil {
			return Snapshot{}, fmt.Errorf("购买结果未确认，不重发：%w", gameError(err))
		}
		next, err := postWriteSnapshot(ctx, c, s)
		if err != nil {
			return Snapshot{}, fmt.Errorf("买礼物后未能查账，不再操作：%w", err)
		}
		p.observe(next)
		return next, nil
	}
	return p.gifts.lowerBalance(s, stockNow, buyOne)
}

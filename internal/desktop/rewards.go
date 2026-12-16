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

// Verified the DXT zhp_goods table for 4.0.52 / 0.16.303 against catalog/goods.json.
const shopHash = "4138629d5ebc65ae90709085717ff3f8b3110571"
const amount = 18000
const price = 15000

type gift struct {
	ID   uint64
	Name string
}

var gifts = []gift{{4, "美味果酒"}, {2, "懷舊掌上型遊戲機"}, {6, "熊公仔"}, {8, "樸素的小裙子"}}

type stock struct {
	Gift gift
	Left int
}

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

// The SDK supplies the shelf and purchase counts. The assistant owns the
// reviewed prices and limits used for display and for automatic purchases.
func shelfCounts(shop majsoul.Shop) (map[uint64]int, error) {
	shelf := make(map[uint64]int, len(shop.Goods))
	for _, row := range shop.Goods {
		id := uint64(row.ID)
		meta, ok := shopGoods[id]
		if !ok || uint64(row.Bought) > uint64(meta.Limit) {
			return nil, errors.New("货架信息与已核对的配置不一致")
		}
		if _, exists := shelf[id]; exists {
			return nil, errors.New("库存表重复")
		}
		shelf[id] = int(row.Bought)
	}
	return shelf, nil
}

func stockList(shop majsoul.Shop) ([]stock, error) {
	shelf, err := shelfCounts(shop)
	if err != nil {
		return nil, err
	}
	var found []stock
	for _, g := range gifts {
		count, ok := shelf[g.ID]
		if !ok {
			continue
		}
		meta := shopGoods[g.ID]
		if meta.Price != price || meta.Limit != 4 {
			return nil, errors.New("绿礼物价格或限购数量有变化，停止购买")
		}
		if count < meta.Limit {
			found = append(found, stock{g, meta.Limit - count})
		}
	}
	return found, nil
}

// Leave less than the price of a green gift before claiming.
func plannedGifts(balance int, enabled bool) int {
	if !enabled || balance < price {
		return 0
	}
	return balance / price
}
func lowerBalance(start Snapshot, inventory func() ([]stock, error), buyOne func(gift) (Snapshot, error)) (Snapshot, int, error) {
	s := start
	bought := 0
	for remaining := plannedGifts(s.Balance, true); remaining > 0; remaining = plannedGifts(s.Balance, true) {
		if s.Claimed || s.Playing || s.Rank != 4 {
			return s, bought, errors.New("当前领取条件变化，不再购买")
		}
		items, e := inventory()
		if e != nil {
			return s, bought, e
		}
		total := 0
		var next gift
		for _, v := range items {
			if v.Left > 0 {
				if next.ID == 0 {
					next = v.Gift
				}
				total += v.Left
			}
		}
		if total < remaining {
			return s, bought, fmt.Errorf("至少需要 %d 件绿礼物，已核对库存 %d 件，不再购买", remaining, total)
		}
		after, e := buyOne(next)
		if e != nil {
			return s, bought, e
		}
		if after.Balance != s.Balance-price {
			return s, bought, errors.New("购买后余额与单件价格不符，停止")
		}
		bought++
		s = after
	}
	return s, bought, nil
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
	buy, month  bool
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
	if !p.buy && before >= amount {
		return "余额达到门槛，未启用购买绿礼物", nil
	}
	if plannedGifts(before, p.buy) > 0 {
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
		name = fmt.Sprintf("（先购买 %d 件绿礼物）", qty)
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
		return stockList(shop)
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
	return lowerBalance(s, stockNow, buyOne)
}

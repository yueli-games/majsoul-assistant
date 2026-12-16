package desktop

import (
	"errors"
	"fmt"

	"github.com/yueli-games/majsoul-go"
)

const (
	greenPrice = 15000
	bluePrice  = 75000
)

type gift struct {
	ID, Item     uint64
	Price, Limit int
}

// Only these reviewed shop IDs may be purchased. Order is independent of
// the server's shelf order. Use the same family priority for both colors.
var gifts = [...]gift{
	{12, 303042, bluePrice, 2}, {10, 303022, bluePrice, 2},
	{14, 303062, bluePrice, 2}, {16, 303082, bluePrice, 2},
	{9, 303012, bluePrice, 2}, {11, 303032, bluePrice, 2},
	{13, 303052, bluePrice, 2}, {15, 303072, bluePrice, 2},
	{4, 303041, greenPrice, 4}, {2, 303021, greenPrice, 4},
	{6, 303061, greenPrice, 4}, {8, 303081, greenPrice, 4},
	{1, 303011, greenPrice, 4}, {3, 303031, greenPrice, 4},
	{5, 303051, greenPrice, 4}, {7, 303071, greenPrice, 4},
}

type stock struct {
	Gift gift
	Left int
}

// Verify the entire shelf before exposing even one purchasable item.
func checkedShelf(shop majsoul.Shop) (map[uint64]int, []stock, error) {
	left := make(map[uint64]int, len(shop.Goods))
	for _, row := range shop.Goods {
		id := uint64(row.ID)
		meta, ok := shopGoods[id]
		if !ok || uint64(row.Bought) > uint64(meta.Limit) {
			return nil, nil, errors.New("货架信息与已核对的配置不一致")
		}
		if _, exists := left[id]; exists {
			return nil, nil, errors.New("库存表重复")
		}
		left[id] = meta.Limit - int(row.Bought)
	}
	var available []stock
	for _, g := range gifts {
		if shopGoods[g.ID] != (goodsMeta{Item: g.Item, Price: g.Price, Limit: g.Limit}) {
			return nil, nil, errors.New("礼物编号、价格或限购数量有变化，停止购买")
		}
		if left[g.ID] > 0 {
			available = append(available, stock{g, left[g.ID]})
		}
	}
	return left, available, nil
}

type giftPolicy struct{ green, blue bool }

func (s Settings) gifts() giftPolicy {
	return giftPolicy{green: s.Buy, blue: s.BuyBlue}
}

func (p giftPolicy) enabled() bool { return p.green || p.blue }
func (p giftPolicy) canBuy(balance int) bool {
	return p.green && balance >= greenPrice || p.blue && balance >= bluePrice
}

type giftOrder struct {
	stock
	count int
}

type purchasePlan struct {
	orders []giftOrder
	giftTotals
}

type giftTotals struct {
	blue, green int
	after       int
}

func (v giftTotals) count() int { return v.blue + v.green }

func (v giftTotals) summary() string {
	switch {
	case v.blue > 0 && v.green > 0:
		return fmt.Sprintf("蓝色 %d 件、绿色 %d 件", v.blue, v.green)
	case v.blue > 0:
		return fmt.Sprintf("蓝色礼物 %d 件", v.blue)
	default:
		return fmt.Sprintf("绿色礼物 %d 件", v.green)
	}
}

var (
	errBlueRemainder = errors.New("只买蓝色礼物无法把余额降到 18,000 以下，未购买")
	errGiftStock     = errors.New("已启用的礼物库存不足，停止购买")
)

func (p giftPolicy) needsGreen(balance int) bool {
	return p.blue && !p.green && balance%bluePrice >= amount
}

// The window and scheduler share this calculation. A real empty shelf is
// never an estimate. Require a complete plan before spending even one coin.
func (p giftPolicy) plan(balance int, available []stock) (purchasePlan, error) {
	plan := purchasePlan{giftTotals: giftTotals{after: balance}}
	if p.needsGreen(balance) {
		return purchasePlan{}, errBlueRemainder
	}
	for _, item := range available {
		g := item.Gift
		if !(p.blue && g.Price == bluePrice || p.green && g.Price == greenPrice) {
			continue
		}
		n := min(item.Left, plan.after/g.Price)
		if n <= 0 {
			continue
		}
		plan.orders = append(plan.orders, giftOrder{item, n})
		plan.after -= n * g.Price
		if g.Price == bluePrice {
			plan.blue += n
		} else {
			plan.green += n
		}
	}
	if p.canBuy(plan.after) {
		return purchasePlan{}, errGiftStock
	}
	return plan, nil
}

// The maximum shelf is for display only, before a current shelf is available.
func (p giftPolicy) estimate(balance int) (purchasePlan, error) {
	available := make([]stock, 0, len(gifts))
	for _, g := range gifts {
		available = append(available, stock{g, g.Limit})
	}
	return p.plan(balance, available)
}

func (p giftPolicy) lowerBalance(start Snapshot, inventory func() ([]stock, error), buyOne func(gift) (Snapshot, error)) (Snapshot, int, error) {
	s, bought := start, 0
	var previous stock
	for p.canBuy(s.Balance) {
		if s.Claimed || s.Playing || s.Rank != 4 {
			return s, bought, errors.New("当前领取条件变化，不再购买")
		}
		items, err := inventory()
		if err != nil {
			return s, bought, err
		}
		// A confirmed debit must also consume a unit on a subsequent shelf.
		// A stale listing could otherwise cause repeated orders for a sold-out gift.
		for _, row := range items {
			if row.Gift.ID == previous.Gift.ID && row.Left >= previous.Left {
				return s, bought, errors.New("购买后库存未减少，停止购买")
			}
		}
		plan, err := p.plan(s.Balance, items)
		if err != nil {
			return s, bought, err
		}
		previous = plan.orders[0].stock
		after, err := buyOne(previous.Gift)
		if err != nil {
			return s, bought, err
		}
		if after.Balance != s.Balance-previous.Gift.Price {
			return s, bought, errors.New("购买后余额与单件价格不符，停止")
		}
		bought++
		s = after
	}
	return s, bought, nil
}

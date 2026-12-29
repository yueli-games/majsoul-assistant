package desktop

import (
	"errors"
	"maps"

	"github.com/yueli-games/majsoul-go"
)

const (
	greenPrice     = 15000
	bluePrice      = 75000
	giftDailyLimit = 150000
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

var (
	errGiftLimit = errors.New("今日剩余额度不够领复活币，未买礼物")
	errGiftStock = errors.New("礼物库存不足，停止购买")
)

// Blue costs exactly five green gifts. Spend whole units up to the smaller
// of the wallet and today's allowance, but never start an unclaimable run.
func giftSpend(balance, remaining int) (int, error) {
	spend := min(balance, remaining) / greenPrice * greenPrice
	if balance-spend >= amount {
		return 0, errGiftLimit
	}
	return spend, nil
}

// Prove the whole remaining order is in stock before returning its first
// unit. checkedShelf orders blue before green, then by gift family.
func nextGift(spend int, items []stock) (stock, error) {
	var first stock
	for _, item := range items {
		n := min(item.Left, spend/item.Gift.Price)
		if n <= 0 {
			continue
		}
		if first.Left == 0 {
			first = item
		}
		spend -= n * item.Gift.Price
		if spend == 0 {
			return first, nil
		}
	}
	return stock{}, errGiftStock
}

// The only permissible change between consecutive orders is one unit of
// the purchased listing. A sold-out listing may be omitted. A restock,
// unrelated purchase, or change of shelf invalidates the remaining plan.
type orderShelf struct {
	left       map[uint64]int
	free, paid majsoul.RefreshCount
}

func (old orderShelf) confirms(id uint64, next orderShelf) bool {
	if old.free != next.free || old.paid != next.paid || old.left[id] < 1 {
		return false
	}
	old.left = maps.Clone(old.left)
	old.left[id]--
	if _, ok := next.left[id]; !ok && old.left[id] == 0 {
		delete(old.left, id)
	}
	return maps.Equal(old.left, next.left)
}

func lowerBalance(s Snapshot, spend int, inventory func() (majsoul.Shop, error), buyOne func(gift, Snapshot) (Snapshot, error)) (Snapshot, int, error) {
	bought := 0
	var last orderShelf
	var previous stock
	for spend > 0 {
		if !s.coins().canPlan() {
			return s, bought, errors.New("当前领取条件变化，不再购买")
		}
		shop, err := inventory()
		if err != nil {
			return s, bought, err
		}
		left, items, err := checkedShelf(shop)
		if err != nil {
			return s, bought, err
		}
		current := orderShelf{left, shop.FreeRefresh, shop.PaidRefresh}
		if bought > 0 && !last.confirms(previous.Gift.ID, current) {
			return s, bought, errors.New("购买后货架变化与订单不符，已停止，请在游戏内核对")
		}
		last = current
		previous, err = nextGift(spend, items)
		if err != nil {
			return s, bought, err
		}
		after, err := buyOne(previous.Gift, s)
		if err != nil {
			return s, bought, err
		}
		bought++
		spend -= previous.Gift.Price
		s = after
	}
	return s, bought, nil
}

package desktop

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const shopHash = "db7d7b835fdaffb53a1f456f41364312e81209b2"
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
	h, err := public(ctx, origin+"/assetbundles/DXT/bundle_hash.txt")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(h)) != shopHash {
		return errors.New("商店配置有变化，无法核对价格和库存")
	}
	return nil
}

// The display catalog describes the entire shelf. Purchases remain restricted
// to the separate ordered list of verified green gifts above.
func shelfCounts(f Fields) (map[uint64]uint64, error) {
	shop, err := f.nested(2)
	if err != nil {
		return nil, err
	}
	zhp, err := shop.nested(1)
	if err != nil {
		return nil, errors.New("未返回杂货屋")
	}
	ids, err := zhp.repeatedUint32(1)
	if err != nil {
		return nil, err
	}
	counts := map[uint64]uint64{}
	err = zhp.each(2, func(row Fields) error {
		if row.numbers(1, 2) != nil || row.num(1) == 0 {
			return errors.New("库存表无法确认")
		}
		id := row.num(1)
		if _, ok := counts[id]; ok {
			return errors.New("库存表重复")
		}
		counts[id] = row.num(2)
		return nil
	})
	if err != nil {
		return nil, err
	}
	shelf := make(map[uint64]uint64, len(ids))
	for _, id := range ids {
		if id == 0 {
			return nil, errors.New("货架编号无效")
		}
		shelf[id] = counts[id]
	}
	return shelf, nil
}

func stockList(f Fields) ([]stock, error) {
	shelf, err := shelfCounts(f)
	if err != nil {
		return nil, err
	}
	var found []stock
	for _, g := range gifts {
		if count, ok := shelf[g.ID]; ok && count < 4 {
			found = append(found, stock{g, 4 - int(count)})
		}
	}
	return found, nil
}
func chooseGift(f Fields) (gift, error) {
	list, e := stockList(f)
	if e != nil {
		return gift{}, e
	}
	if len(list) == 0 {
		return gift{}, errors.New("没有已核对的绿色礼物库存")
	}
	return list[0].Gift, nil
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
func executeRewards(ctx context.Context, cred []byte, claim, buy, month bool, beforeLogin, beforeWrite func() error, observe func(Snapshot)) (text string, err error) {
	c, s, e := sessionFirst(ctx, cred, claim, beforeLogin)
	if e != nil {
		return "", e
	}
	defer func() {
		if c != nil {
			c.close()
		}
	}()
	if observe != nil {
		observe(s)
	}
	if !claim {
		text := "未领取"
		if s.Claimed {
			text = "已领取"
		}
		return "余额 " + strconv.Itoa(s.Balance) + " 铜币 · 今天" + text, nil
	}
	if s.Playing {
		return "", errors.New("账号有未结束的对局，未操作")
	}
	if month {
		monthText, paid, monthErr := claimMonthTicket(ctx, c.rpc, beforeWrite)
		defer func() {
			if text == "" {
				text = monthText
			} else if monthText != "" {
				text = monthText + " · " + text
			}
			err = errors.Join(monthErr, err)
		}()
		// A write may have reached the server, or the socket may be unusable.
		// Do not send any more writes on this run after an uncertain result.
		if monthErr != nil {
			return "", nil
		}
		if paid {
			// The ticket receipt reports jade, not the copper balance.
			// Confirm the account before using its balance for a purchase.
			fresh, err := fetchOwnAccount(ctx, c.rpc, s)
			if err != nil {
				return "", fmt.Errorf("月卡已领，余额核对失败，停止后续操作：%w", err)
			}
			s = fresh
			if observe != nil {
				observe(s)
			}
		}
	}
	if s.Claimed {
		return "复活币今天已领", nil
	}
	if s.Rank != 4 {
		return "", errors.New("当前不是雀豪，未操作")
	}
	before := s.Balance
	name := ""
	if !buy && before >= amount {
		return "余额达到门槛，未启用购买绿礼物", nil
	}
	if plannedGifts(before, buy) > 0 {
		if e := verifyShop(ctx); e != nil {
			return "", fmt.Errorf("未购买：%w", e)
		}
		var qty int
		s, qty, e = lowerBalance(s, func() ([]stock, error) {
			r, e := c.rpc(ctx, "Lobby.fetchShopInfo", nil)
			if e != nil {
				return nil, e
			}
			return stockList(r)
		}, func(g gift) (Snapshot, error) {
			if beforeWrite != nil {
				if err := beforeWrite(); err != nil {
					return Snapshot{}, err
				}
			}
			if _, e = c.rpc(ctx, "Lobby.buyFromZHP", joinBytes(vv(1, g.ID), vv(2, 1))); e != nil {
				return Snapshot{}, fmt.Errorf("购买结果未确认，不重发：%w", e)
			}
			c.close()
			var next Snapshot
			c, next, e = session(ctx, cred, true)
			if e != nil {
				return Snapshot{}, fmt.Errorf("买礼物后未能查账，不再操作：%w", e)
			}
			if next.accountID != s.accountID {
				return Snapshot{}, errors.New("购买后核验账户不一致，停止")
			}
			if observe != nil {
				observe(next)
			}
			return next, nil
		})
		if e != nil {
			if qty > 0 {
				return "", fmt.Errorf("已核对买了 %d 件，未领取：%w", qty, e)
			}
			return "", e
		}
		name = fmt.Sprintf("（先购买 %d 件绿礼物）", qty)
	}
	if s.Balance >= amount || s.Claimed || s.Playing || s.Rank != 4 {
		return "", errors.New("当前状态不满足领取条件，未领取")
	}
	if beforeWrite != nil {
		if err := beforeWrite(); err != nil {
			return "", err
		}
	}
	if _, e = c.rpc(ctx, "Lobby.gainReviveCoin", nil); e != nil {
		return "", fmt.Errorf("领取未确认，不重发：%w", e)
	}
	c.close()
	c, after, e := session(ctx, cred, false)
	if e != nil {
		return "", fmt.Errorf("领取后未能查账，不重发：%w", e)
	}
	if after.accountID != s.accountID {
		return "", errors.New("领取后核验账户不一致，不重发")
	}
	if observe != nil {
		observe(after)
	}
	if !after.Claimed || after.Balance-s.Balance != amount {
		return "", errors.New("领取后余额或状态不符，不重发")
	}
	return fmt.Sprintf("已领取 18,000 铜币%s，余额 %d → %d", name, before, after.Balance), nil
}

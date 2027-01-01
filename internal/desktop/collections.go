package desktop

import (
	"cmp"
	"context"
	"slices"

	"github.com/yueli-games/majsoul-go"
)

type bagItem struct {
	ID uint64 `json:"id"`
	itemMeta
	Count uint64 `json:"count"`
}

type bagInfo struct {
	Items []bagItem `json:"items"`
}

func readBag(ctx context.Context, r *reader) (any, error) {
	bag, err := r.client.Bag(ctx)
	if err != nil {
		return nil, err
	}
	return summarizeBag(bag), nil
}

func summarizeBag(bag []majsoul.Item) bagInfo {
	out := bagInfo{Items: make([]bagItem, 0, len(bag))}
	for _, row := range bag {
		id := uint64(row.ID)
		out.Items = append(out.Items, bagItem{ID: id, itemMeta: items[id], Count: uint64(row.Count)})
	}
	slices.SortFunc(out.Items, func(a, b bagItem) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

type shelfItem struct {
	ID        uint64 `json:"id"`
	Name      string `json:"name"`
	Price     int    `json:"price"`
	Remaining int    `json:"remaining"`
	AutoGift  bool   `json:"auto_gift"`
}

type shopInfo struct {
	Goods         []shelfItem `json:"goods"`
	VerifiedStock int         `json:"verified_stock"`
	stock         []stock
	Balance       int  `json:"balance"`
	BalanceKnown  bool `json:"balance_known"`
}

func readShop(ctx context.Context, r *reader) (any, error) {
	if err := r.client.verifyShop(ctx); err != nil {
		return nil, err
	}
	shop, err := r.client.Shop(ctx)
	if err != nil {
		return nil, err
	}
	shelf, available, err := checkedShelf(shop)
	if err != nil {
		return nil, err
	}
	w := r.client.Wallet()
	out := shopInfo{Goods: []shelfItem{}, Balance: int(w.Copper), BalanceKnown: w.Known, stock: available}
	for id, left := range shelf {
		meta := shopGoods[id]
		auto := slices.ContainsFunc(gifts[:], func(g gift) bool { return g.ID == id })
		if auto {
			out.VerifiedStock += left
		}
		out.Goods = append(out.Goods, shelfItem{
			ID: id, Name: items[meta.Item].Name, Price: meta.Price, Remaining: left, AutoGift: auto,
		})
	}
	slices.SortFunc(out.Goods, func(a, b shelfItem) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

type dailyTask struct {
	ID uint64 `json:"id"`
	taskMeta
	Count    uint64 `json:"count"`
	Achieved bool   `json:"achieved"`
	Rewarded bool   `json:"rewarded"`
	Failed   bool   `json:"failed"`
}

type taskInfo struct {
	Tasks      []dailyTask `json:"tasks"`
	Ready      int         `json:"ready"`
	ReadyCoins uint64      `json:"ready_coins"`
}

func readTasks(ctx context.Context, r *reader) (any, error) {
	daily, err := r.client.DailyTasks(ctx)
	if err != nil {
		return nil, err
	}
	out := taskInfo{Tasks: []dailyTask{}}
	for _, row := range daily.Tasks {
		id := uint64(row.ID)
		task := dailyTask{ID: id, taskMeta: dailyTasks[id], Count: uint64(row.Counter),
			Achieved: row.Achieved, Rewarded: row.Rewarded, Failed: row.Failed}
		if task.Achieved && !task.Rewarded && !task.Failed {
			out.Ready++
			out.ReadyCoins += task.Coins
		}
		out.Tasks = append(out.Tasks, task)
	}
	return out, nil
}

type character struct {
	ID         uint64 `json:"id"`
	Name       string `json:"name,omitempty"`
	CV         string `json:"cv,omitempty"`
	Birthday   string `json:"birthday,omitempty"`
	Favorite   string `json:"favorite,omitempty"`
	SkinID     uint64 `json:"skin_id,omitempty"`
	Bond       uint64 `json:"bond"`
	Experience uint64 `json:"experience"`
	Contract   bool   `json:"contract"`
	Main       bool   `json:"main"`
}

type characterInfo struct {
	Characters []character `json:"characters"`
	Skins      []uint64    `json:"skins"`
	Contracts  int         `json:"contracts"`
	Sent       uint64      `json:"sent"`
	Limit      uint64      `json:"limit"`
}

func characterProfile(id uint64) character {
	meta := profiles[id]
	return character{ID: id, Name: meta.Name, CV: meta.CV, Birthday: meta.Birthday, Favorite: giftFamilies[meta.Favorite]}
}

func readCharacters(ctx context.Context, r *reader) (any, error) {
	roster, err := r.client.Characters(ctx)
	if err != nil {
		return nil, err
	}
	out := characterInfo{Characters: []character{}, Skins: ids64(roster.Skins),
		Sent: uint64(roster.GiftsSent), Limit: uint64(roster.GiftLimit)}
	for _, row := range roster.Roster {
		c := characterProfile(uint64(row.ID))
		c.Bond, c.Experience, c.SkinID = uint64(row.Bond), uint64(row.Experience), uint64(row.SkinID)
		c.Contract, c.Main = row.Contract, row.ID == roster.MainID
		if c.Contract {
			out.Contracts++
		}
		out.Characters = append(out.Characters, c)
	}
	slices.SortStableFunc(out.Characters, func(a, b character) int {
		if a.Main != b.Main {
			if a.Main {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Bond, a.Bond)
	})
	return out, nil
}

type achievement struct {
	ID       uint64 `json:"id"`
	Name     string `json:"name,omitempty"`
	Achieved uint64 `json:"achieved_unix"`
}
type achievementInfo struct {
	Completed []achievement `json:"completed"`
}

func readAchievements(ctx context.Context, r *reader) (any, error) {
	achievements, err := r.client.Achievements(ctx)
	if err != nil {
		return nil, err
	}
	out := achievementInfo{Completed: []achievement{}}
	for _, row := range achievements.Progress {
		if row.Achieved {
			id := uint64(row.ID)
			out.Completed = append(out.Completed, achievement{ID: id, Name: achievementNames[id], Achieved: unixSeconds(row.AchievedAt)})
		}
	}
	slices.SortStableFunc(out.Completed, func(a, b achievement) int { return cmp.Compare(b.Achieved, a.Achieved) })
	return out, nil
}

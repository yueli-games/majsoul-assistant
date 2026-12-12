package desktop

import (
	"cmp"
	"context"
	"errors"
	"slices"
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
	f, err := r.call(ctx, "Lobby.fetchBagInfo", nil)
	if err != nil {
		return nil, err
	}
	bag, err := f.nested(2)
	if err != nil {
		return nil, err
	}
	out := bagInfo{Items: []bagItem{}}
	err = bag.each(1, func(row Fields) error {
		id := row.num(1)
		if row.numbers(1, 2) != nil || id == 0 {
			return errors.New("物品编号或数量无效")
		}
		if count := row.num(2); count > 0 {
			out.Items = append(out.Items, bagItem{ID: id, itemMeta: items[id], Count: count})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out.Items, func(a, b bagItem) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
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
	Balance       int         `json:"balance"`
}

func readShop(ctx context.Context, r *reader) (any, error) {
	if err := r.checkShop(ctx); err != nil {
		return nil, err
	}
	f, err := r.call(ctx, "Lobby.fetchShopInfo", nil)
	if err != nil {
		return nil, err
	}
	shelf, err := shelfCounts(f)
	if err != nil {
		return nil, err
	}
	out := shopInfo{Goods: []shelfItem{}, Balance: r.account.Balance}
	for id, bought := range shelf {
		meta, ok := shopGoods[id]
		if !ok || int(bought) > meta.Limit {
			return nil, errors.New("货架信息与已核对的配置不一致")
		}
		auto := slices.ContainsFunc(gifts, func(g gift) bool { return g.ID == id })
		left := meta.Limit - int(bought)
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
	f, err := r.call(ctx, "Lobby.fetchDailyTask", nil)
	if err != nil {
		return nil, err
	}
	out := taskInfo{Tasks: []dailyTask{}}
	err = f.each(2, func(row Fields) error {
		id := row.num(1)
		if id == 0 || row.numbers(1, 2) != nil || row.flags(3, 4, 5) != nil {
			return errors.New("任务进度格式有变化")
		}
		task := dailyTask{ID: id, taskMeta: dailyTasks[id], Count: row.num(2), Achieved: row.num(3) == 1, Rewarded: row.num(4) == 1, Failed: row.num(5) == 1}
		if task.Achieved && !task.Rewarded && !task.Failed {
			out.Ready++
			out.ReadyCoins += task.Coins
		}
		out.Tasks = append(out.Tasks, task)
		return nil
	})
	if err != nil {
		return nil, err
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
	f, err := r.call(ctx, "Lobby.fetchCharacterInfo", nil)
	if err != nil {
		return nil, err
	}
	if err = f.numbers(4, 5, 6); err != nil {
		return nil, err
	}
	skins, err := f.repeatedUint32(3)
	if err != nil {
		return nil, errors.New("装扮编号格式有变化")
	}
	out := characterInfo{Characters: []character{}, Skins: skins, Sent: f.num(5), Limit: f.num(6)}
	err = f.each(2, func(row Fields) error {
		id := row.num(1)
		if id == 0 || row.numbers(1, 2, 3, 5) != nil || row.flags(6) != nil {
			return errors.New("雀士信息格式有变化")
		}
		c := characterProfile(id)
		c.Bond, c.Experience, c.SkinID = row.num(2), row.num(3), row.num(5)
		c.Contract, c.Main = row.num(6) == 1, id == f.num(4)
		if c.Contract {
			out.Contracts++
		}
		out.Characters = append(out.Characters, c)
		return nil
	})
	if err != nil {
		return nil, err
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
	f, err := r.call(ctx, "Lobby.fetchAchievement", nil)
	if err != nil {
		return nil, err
	}
	out := achievementInfo{Completed: []achievement{}}
	err = f.each(2, func(row Fields) error {
		id := row.num(1)
		if id == 0 || row.numbers(1, 5) != nil || row.flags(3) != nil {
			return errors.New("成就记录格式有变化")
		}
		if row.num(3) == 1 {
			out.Completed = append(out.Completed, achievement{ID: id, Name: achievementNames[id], Achieved: row.num(5)})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(out.Completed, func(a, b achievement) int { return cmp.Compare(b.Achieved, a.Achieved) })
	return out, nil
}

package desktop

import (
	"embed"
	"encoding/json"
	"fmt"
)

// Only display metadata lives here. No response, account data or executable
// configuration is included. In particular this never grants purchase rights.
// See docs/tools.md for the source revision and fields used.
//
//go:embed catalog/*.json
var labels embed.FS

type taskMeta struct {
	Goal   string `json:"goal,omitempty"`
	Target uint64 `json:"target,omitempty"`
	Coins  uint64 `json:"coins,omitempty"`
}
type itemMeta struct {
	Name     string `json:"name,omitempty"`
	Category uint64 `json:"category"`
}
type profile struct {
	Name        string `json:"name"`
	CV          string `json:"cv"`
	Birthday    string `json:"birthday,omitempty"`
	Favorite    int    `json:"favorite"`
	InitialSkin uint64 `json:"initial_skin"`
}

var giftFamilies = [...]string{"", "曲奇", "游戏机", "美术品", "酒", "宝石", "熊公仔", "同人志", "洋装"}

type goodsMeta struct {
	Item  uint64 `json:"item"`
	Price int    `json:"price"`
	Limit int    `json:"limit"`
}

func table[T any](name string) map[uint64]T {
	b, err := labels.ReadFile("catalog/" + name + ".json")
	if err != nil {
		panic(err)
	}
	var items map[uint64]T
	if err = json.Unmarshal(b, &items); err != nil {
		panic(fmt.Errorf("%s: %w", name, err))
	}
	return items
}

var (
	levelNames       = table[string]("level")
	roomNames        = table[string]("room")
	profiles         = table[profile]("character")
	achievementNames = table[string]("achievement")
	dailyTasks       = table[taskMeta]("daily")
	items            = table[itemMeta]("item")
	shopGoods        = table[goodsMeta]("goods")
	artwork          = table[pictureSpec]("artwork")
)

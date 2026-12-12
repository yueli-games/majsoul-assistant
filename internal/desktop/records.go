package desktop

import (
	"context"
	"errors"
	"math"
	"regexp"
)

const recordCount = 30

type match struct {
	UUID     string `json:"uuid"`
	Ended    uint64 `json:"ended_unix"`
	Room     string `json:"room,omitempty"`
	Mode     uint64 `json:"mode_id"`
	Category uint64 `json:"category"`
	Players  int    `json:"players"`
	Place    int    `json:"place"`
	Points   int32  `json:"points"`
	Delta    int32  `json:"grading_score"`
	Level    uint64 `json:"level_id"`
}

type recordsInfo struct {
	Matches  []match `json:"matches"`
	Excluded int     `json:"excluded"`
}

func readRecords(ctx context.Context, r *reader) (any, error) {
	// The unfiltered first page. Never look up another player's history.
	f, err := r.call(ctx, "Lobby.fetchGameRecordList", vv(2, recordCount))
	if err != nil {
		return nil, err
	}
	if len(f[3]) > recordCount {
		return nil, errors.New("返回牌谱数量超出请求范围")
	}
	out := recordsInfo{Matches: []match{}}
	err = f.each(3, func(row Fields) error {
		game, ok, err := personalMatch(row, r.account.accountID)
		if err != nil {
			return err
		}
		if ok {
			out.Matches = append(out.Matches, game)
		} else {
			out.Excluded++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

var recordID = regexp.MustCompile("^[0-9A-Za-z_-]{1,100}$")

// The result is in final placement order (including ties). Seat 0 is a legal,
// usually omitted, scalar. Match the account to a seat before reading points.
func personalMatch(row Fields, accountID uint64) (match, bool, error) {
	var game match
	if err := row.numbers(3); err != nil {
		return game, false, err
	}
	if !recordID.Match(row.buf(1)) || row.num(3) == 0 || len(row[12]) == 0 {
		return game, false, nil
	}
	game.UUID = string(row.buf(1))
	game.Ended = row.num(3)
	result, err := row.nested(12)
	if err != nil {
		return game, false, err
	}
	game.Players = len(result[1])
	if game.Players != 3 && game.Players != 4 {
		return game, false, nil
	}
	config, err := row.nested(5)
	if err != nil {
		return game, false, err
	}
	if err = config.numbers(1); err != nil {
		return game, false, err
	}
	game.Category = config.num(1)
	if len(config[3]) > 0 {
		meta, err := config.nested(3)
		if err != nil {
			return game, false, err
		}
		if err = meta.numbers(2); err != nil {
			return game, false, err
		}
		game.Mode = meta.num(2)
		game.Room = roomNames[game.Mode]
	}
	var seat uint64
	found := false
	err = row.each(11, func(a Fields) error {
		if err := a.numbers(1, 2); err != nil {
			return err
		}
		if a.num(1) != accountID || accountID == 0 {
			return nil
		}
		if found {
			return errors.New("牌谱重复记录了同一账号")
		}
		seat, found = a.num(2), true
		tag := 7
		if game.Players == 3 {
			tag = 8
		}
		if len(a[tag]) > 0 {
			level, err := a.nested(tag)
			if err != nil {
				return err
			}
			if err = level.numbers(1); err != nil {
				return err
			}
			game.Level = level.num(1)
		}
		return nil
	})
	if err != nil || !found {
		return game, false, err
	}
	var seen [4]bool
	place := 0
	err = result.each(1, func(player Fields) error {
		place++
		id := player.num(1)
		if player.numbers(1) != nil || id >= uint64(game.Players) || seen[id] {
			return errors.New("牌谱结算座位无效")
		}
		seen[id] = true
		if id == seat {
			game.Place = place
			points, err := player.signed(3)
			if err != nil {
				return err
			}
			game.Points = points
			game.Delta, err = player.signed(5)
			return err
		}
		return nil
	})
	return game, game.Place != 0, err
}

func (f Fields) signed(tag int) (int32, error) {
	v := f.num(tag)
	if len(f[tag]) > 1 || len(f[tag]) == 1 && f[tag][0].wire != 0 || v > math.MaxInt32 && v < uint64(math.MaxUint64-math.MaxInt32) {
		return 0, errors.New("牌谱点数格式无效")
	}
	return int32(v), nil
}

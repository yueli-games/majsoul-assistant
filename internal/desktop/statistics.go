package desktop

import (
	"cmp"
	"context"
	"errors"
	"slices"
)

type modeStats struct {
	Mode      uint64   `json:"mode"`
	Games     uint64   `json:"games"`
	Places    []uint64 `json:"places"`
	Rounds    uint64   `json:"rounds"`
	Calls     uint64   `json:"calls"`
	Riichi    uint64   `json:"riichi"`
	MaxRepeat uint64   `json:"max_repeat"`
}

type rankStats struct {
	Total        []modeStats `json:"total"`
	Month        []modeStats `json:"month"`
	MonthRefresh uint64      `json:"month_refresh_unix,omitempty"`
}

// Read only the aggregate ranked tables for the account we logged into.
// Level-specific rows overlap the aggregate. Never add them together.
func readStats(ctx context.Context, r *reader) (any, error) {
	if r.account.accountID == 0 {
		return nil, errors.New("未能确认本人的账号编号")
	}
	reply, err := r.call(ctx, "Lobby.fetchAccountStatisticInfo", vv(1, r.account.accountID))
	if err != nil {
		return nil, err
	}
	out := rankStats{Total: []modeStats{}, Month: []modeStats{}}
	if len(reply[3]) == 0 {
		return out, nil
	}
	detail, err := reply.nested(3)
	if err != nil {
		return nil, err
	}
	if len(detail[2]) == 0 {
		return out, nil
	}
	ranked, err := detail.nested(2)
	if err != nil {
		return nil, err
	}
	if err = ranked.numbers(3); err != nil {
		return nil, err
	}
	out.MonthRefresh = ranked.num(3)
	for i, dst := range []*[]modeStats{&out.Total, &out.Month} {
		if len(ranked[i+1]) == 0 {
			continue
		}
		period, err := ranked.nested(i + 1)
		if err != nil {
			return nil, err
		}
		if len(period[1]) == 0 {
			continue
		}
		totals, err := period.nested(1)
		if err != nil {
			return nil, err
		}
		err = totals.each(1, func(f Fields) error {
			if err := f.numbers(1, 2, 6, 9, 10, 12); err != nil {
				return err
			}
			places, err := f.repeatedUint32(3)
			if err != nil {
				return err
			}
			row := modeStats{Mode: f.num(1), Games: f.num(2), Places: places, Rounds: f.num(6), Calls: f.num(9), Riichi: f.num(10), MaxRepeat: f.num(12)}
			if row.Games == 0 {
				return nil
			}
			if len(places) > 4 || row.Riichi > row.Rounds || row.Calls > row.Rounds {
				return errors.New("段位场战绩数值超出范围")
			}
			*dst = append(*dst, row)
			return nil
		})
		if err != nil {
			return nil, err
		}
		slices.SortFunc(*dst, func(a, b modeStats) int { return cmp.Compare(a.Mode, b.Mode) })
	}
	return out, nil
}

type savedMatch struct {
	UUID    string `json:"uuid"`
	Started uint64 `json:"started_unix"`
	Ended   uint64 `json:"ended_unix"`
}
type favoritesInfo struct {
	Records []savedMatch `json:"records"`
	Limit   uint64       `json:"limit"`
}

// The server also sends private remarks. They are deliberately never read.
func readFavorites(ctx context.Context, r *reader) (any, error) {
	reply, err := r.call(ctx, "Lobby.fetchCollectedGameRecordList", nil)
	if err != nil {
		return nil, err
	}
	if err = reply.numbers(3); err != nil {
		return nil, err
	}
	out := favoritesInfo{Records: []savedMatch{}, Limit: reply.num(3)}
	err = reply.each(2, func(row Fields) error {
		if len(row[1]) != 1 || !recordID.Match(row.buf(1)) || row.numbers(3, 4) != nil || row.num(4) != 0 && row.num(4) < row.num(3) {
			return errors.New("收藏牌谱格式有变化")
		}
		out.Records = append(out.Records, savedMatch{UUID: string(row.buf(1)), Started: row.num(3), Ended: row.num(4)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(out.Records, func(a, b savedMatch) int { return cmp.Compare(b.Started, a.Started) })
	return out, nil
}

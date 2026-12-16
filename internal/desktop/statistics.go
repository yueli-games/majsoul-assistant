package desktop

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/yueli-games/majsoul-go"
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
	stats, err := r.client.RankStats(ctx)
	if err != nil {
		return nil, err
	}
	return rankStats{Total: displayModes(stats.Total), Month: displayModes(stats.Month),
		MonthRefresh: unixSeconds(stats.MonthRefreshedAt)}, nil
}

func displayModes(rows []majsoul.ModeStats) []modeStats {
	out := make([]modeStats, 0, len(rows))
	for _, v := range rows {
		out = append(out, modeStats{
			Mode: uint64(v.Mode), Games: uint64(v.Games), Places: ids64(v.Places),
			Rounds: uint64(v.Rounds), Calls: uint64(v.Calls), Riichi: uint64(v.Riichi), MaxRepeat: uint64(v.MaxRepeat),
		})
	}
	slices.SortFunc(out, func(a, b modeStats) int { return cmp.Compare(a.Mode, b.Mode) })
	return out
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
	favorites, err := r.client.Favorites(ctx)
	if err != nil {
		return nil, err
	}
	out := favoritesInfo{Records: []savedMatch{}, Limit: uint64(favorites.Limit)}
	for _, row := range favorites.Records {
		out.Records = append(out.Records, savedMatch{UUID: row.UUID, Started: unixSeconds(row.StartedAt), Ended: unixSeconds(row.EndedAt)})
	}
	slices.SortStableFunc(out.Records, func(a, b savedMatch) int { return cmp.Compare(b.Started, a.Started) })
	return out, nil
}

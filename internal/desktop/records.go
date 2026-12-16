package desktop

import (
	"context"

	"github.com/yueli-games/majsoul-go"
)

type match struct {
	UUID         string `json:"uuid"`
	Ended        uint64 `json:"ended_unix"`
	Room         string `json:"room,omitempty"`
	Mode         uint64 `json:"mode_id"`
	Category     uint64 `json:"category"`
	Players      int    `json:"players"`
	Place        int    `json:"place"`
	Points       int32  `json:"points"`
	Delta        int32  `json:"grading_score"`
	Level        uint64 `json:"level_id"`
	PeakSeasonID uint64 `json:"peak_season_id,omitempty"`
	PeakCategory uint64 `json:"peak_category,omitempty"`
	OriginMR     uint64 `json:"origin_mr,omitempty"`
	FinalMR      uint64 `json:"final_mr,omitempty"`
}

type recordsInfo struct {
	Matches  []match `json:"matches"`
	Excluded int     `json:"excluded"`
}

func readRecords(ctx context.Context, r *reader) (any, error) {
	page, err := r.client.Records(ctx, 0, majsoul.MaxRecordCount)
	if err != nil {
		return nil, err
	}
	out := recordsInfo{Matches: make([]match, 0, len(page.Results)), Excluded: page.Excluded}
	for _, row := range page.Results {
		out.Matches = append(out.Matches, match{
			UUID: row.UUID, Ended: unixSeconds(row.EndedAt),
			Room: roomNames[uint64(row.ModeID)], Mode: uint64(row.ModeID), Category: uint64(row.Category),
			Players: row.Players, Place: row.Place, Points: row.Points, Delta: row.GradingScore, Level: uint64(row.Level.ID),
			PeakSeasonID: uint64(row.PeakSeasonID), PeakCategory: uint64(row.PeakCategory),
			OriginMR: uint64(row.OriginMR), FinalMR: uint64(row.FinalMR),
		})
	}
	return out, nil
}

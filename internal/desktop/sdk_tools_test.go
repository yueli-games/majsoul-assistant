package desktop

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lobby"
	"google.golang.org/protobuf/proto"
)

// Typed SDK results are the boundary between the game and both assistant
// interfaces. Keep private profile data and SDK-specific fields out of JSON.
type toolFixture struct {
	t          *testing.T
	taskErr    error
	shopChecks *int
}

func (c toolFixture) verifyShop(context.Context) error {
	if c.shopChecks != nil {
		(*c.shopChecks)++
	}
	return nil
}

func (toolFixture) Wallet() majsoul.Wallet { return majsoul.Wallet{Copper: 15300, Known: true} }

func (c toolFixture) Queries() lobby.Queries {
	return lobby.BindQueries(func(_ context.Context, name string, _, _ proto.Message) error {
		if name != catalog.FetchGamingInfo {
			c.t.Fatalf("unexpected query %s", name)
		}
		return nil
	})
}

func (toolFixture) ReviveCoin(context.Context) (majsoul.ReviveCoin, error) {
	return majsoul.ReviveCoin{}, nil
}

func (toolFixture) MonthTicket(context.Context) (majsoul.MonthTicket, error) {
	return majsoul.MonthTicket{ID: 2010, LastClaimedAt: ticketTime(161999), ExpiresAt: ticketTime(250000)}, nil
}

func (toolFixture) ServerTime(context.Context) (time.Time, error) { return ticketTime(162000), nil }

func (c toolFixture) Records(_ context.Context, start, count uint32) (majsoul.Records, error) {
	if start != 0 || count != 30 {
		c.t.Fatal("unexpected records page", start, count)
	}
	return majsoul.Records{Excluded: 1, Results: []majsoul.Result{{
		Record:   majsoul.Record{UUID: "example-match", EndedAt: ticketTime(600)},
		Category: 2, ModeID: 9, Players: 3, Place: 3, Points: -500, GradingScore: -33,
		Level: majsoul.Level{ID: 20401}, PeakSeasonID: 81, PeakCategory: 3, OriginMR: 1251, FinalMR: 1232,
	}}}, nil
}

func (toolFixture) RankStats(context.Context) (majsoul.RankStats, error) {
	return majsoul.RankStats{
		Total:            []majsoul.ModeStats{{Mode: 2, Games: 4, Places: []uint32{1, 2, 0, 1}}, {Mode: 1, Games: 1}},
		Month:            []majsoul.ModeStats{{Mode: 2, Games: 2, Rounds: 12, Calls: 5, Riichi: 3, MaxRepeat: 2}},
		MonthRefreshedAt: ticketTime(99),
	}, nil
}

func (toolFixture) Favorites(context.Context) (majsoul.Favorites, error) {
	return majsoul.Favorites{Limit: 10, Records: []majsoul.Record{
		{UUID: "first", StartedAt: ticketTime(10)}, {UUID: "second", StartedAt: ticketTime(20), EndedAt: ticketTime(25)},
	}}, nil
}

func (c toolFixture) DailyTasks(context.Context) (majsoul.DailyTasks, error) {
	return majsoul.DailyTasks{Tasks: []majsoul.Task{
		{ID: 20001, Counter: 3, Achieved: true}, {ID: 20002, Achieved: true, Rewarded: true},
		{ID: 20003, Achieved: true, Failed: true},
	}}, c.taskErr
}

func (toolFixture) Bag(context.Context) ([]majsoul.Item, error) {
	return []majsoul.Item{{ID: 303041, Count: 2}, {ID: 303011, Count: 1}}, nil
}

func (toolFixture) Shop(context.Context) (majsoul.Shop, error) {
	return majsoul.Shop{Goods: []majsoul.Good{{ID: 4, Bought: 1}, {ID: 1}}}, nil
}

func (toolFixture) Characters(context.Context) (majsoul.Characters, error) {
	return majsoul.Characters{MainID: 200001, GiftsSent: 2, GiftLimit: 5, Skins: []uint32{400101, 400201},
		Roster: []majsoul.Character{{ID: 200002, Bond: 5, Contract: true}, {ID: 200001, SkinID: 400101, Bond: 2, Experience: 10}},
	}, nil
}

func (toolFixture) Achievements(context.Context) (majsoul.Achievements, error) {
	return majsoul.Achievements{Progress: []majsoul.Achievement{
		{ID: 100001, Achieved: true, AchievedAt: ticketTime(90)}, {ID: 100002},
		{ID: 100003, Achieved: true, AchievedAt: ticketTime(99)},
	}}, nil
}

func (toolFixture) Mailbox(context.Context) (majsoul.Mailbox, error) {
	return majsoul.Mailbox{Total: 4, Pending: []majsoul.PendingMail{
		{Slots: 2}, {Slots: 1, CreatedAt: ticketTime(5), ExpiresAt: ticketTime(100)},
	}}, nil
}

func (toolFixture) Friends(context.Context) (majsoul.Friends, error) {
	return majsoul.Friends{Total: 4, Limit: 20, Known: 3, Online: 2, Playing: 1}, nil
}

func TestSDKToolBatch(t *testing.T) {
	plan, err := selectTools("all")
	if err != nil {
		t.Fatal(err)
	}
	profile := majsoul.Profile{AccountID: 98765432, Nickname: "private-fixture", Copper: 15300, AvatarID: 400101,
		FourPlayer: majsoul.Level{ID: 10301}, ThreePlayer: majsoul.Level{ID: 20401, Score: 123}}
	checks := 0
	r := reader{account: fromProfile(profile, majsoul.GameIdle, toolFixture{}.Wallet()), client: toolFixture{t: t, shopChecks: &checks}}
	results := make(map[toolKey]any)
	report := r.collect(t.Context(), plan, func() bool { return false }, func(result queryResult) {
		if result.Error != "" || result.Checked.IsZero() {
			t.Fatalf("%s: %s", result.Tool, result.Error)
		}
		results[result.Tool] = result.Data
	})
	if len(results) != 12 || len(report.Results) != len(plan) || checks != 1 || report.Balance != 15300 || report.Three.Score != 123 {
		t.Fatal("incomplete tool batch or invalid account summary")
	}
	for i, result := range report.Results {
		if result.Tool != plan[i].Key {
			t.Fatal("changed CLI result order")
		}
	}
	coins := results[keyRevive].(coinInfo)
	month := results[keyMonth].(ticketInfo)
	if !coins.EligibleWithoutBuying || coins.Claimed || !month.Active || month.Claimed || month.ServerTime != 162000 || month.Expires != 250000 {
		t.Fatal("eligibility or server-day mismatch", coins, month)
	}
	records := results[keyRecords].(recordsInfo)
	want := match{UUID: "example-match", Ended: 600, Room: roomNames[9], Mode: 9, Category: 2, Players: 3, Place: 3, Points: -500, Delta: -33, Level: 20401, PeakSeasonID: 81, PeakCategory: 3, OriginMR: 1251, FinalMR: 1232}
	if records.Excluded != 1 || !slices.Equal(records.Matches, []match{want}) {
		t.Fatal(records)
	}
	stats := results[keyStats].(rankStats)
	if stats.Total[0].Mode != 1 || !slices.Equal(stats.Total[1].Places, []uint64{1, 2, 0, 1}) || stats.Month[0].Riichi != 3 || stats.MonthRefresh != 99 {
		t.Fatal(stats)
	}
	favorites := results[keyFavorites].(favoritesInfo)
	if favorites.Limit != 10 || favorites.Records[0].UUID != "second" || favorites.Records[1].Ended != 0 {
		t.Fatal(favorites)
	}
	tasks := results[keyTasks].(taskInfo)
	if tasks.Ready != 1 || tasks.ReadyCoins != 1500 || tasks.Tasks[0].Count != 3 || !tasks.Tasks[2].Failed {
		t.Fatal(tasks)
	}
	bag := results[keyBag].(bagInfo)
	shop := results[keyShop].(shopInfo)
	if bag.Items[0].ID != 303011 || bag.Items[1].Count != 2 || bag.Items[1].Name == "" || shop.Balance != coins.Balance || shop.VerifiedStock != 7 || !shop.Goods[0].AutoGift || !shop.Goods[1].AutoGift || shop.Goods[1].Price != greenPrice {
		t.Fatal(bag, shop)
	}
	roster := results[keyCharacters].(characterInfo)
	if roster.Contracts != 1 || !roster.Characters[0].Main || roster.Characters[0].SkinID != 400101 || roster.Sent != 2 || roster.Limit != 5 || len(roster.Skins) != 2 {
		t.Fatal(roster)
	}
	completed := results[keyAchievements].(achievementInfo).Completed
	mail := results[keyMail].(mailSummary)
	friends := results[keyFriends].(friendsInfo)
	if len(completed) != 2 || completed[0].ID != 100003 || mail.Count != 4 || mail.Pending[0].Expires != 100 || mail.Pending[1].Slots != 2 || friends != (friendsInfo{Total: 4, Limit: 20, Known: 3, Online: 2, Playing: 1}) {
		t.Fatal(completed, mail, friends)
	}
	raw, err := json.Marshal(report)
	if err != nil || strings.Contains(string(raw), profile.Nickname) || strings.Contains(string(raw), "98765432") {
		t.Fatal("private profile data in CLI response or invalid JSON")
	}
}

func TestSDKBatchPartialFailure(t *testing.T) {
	plan, err := selectTools("tasks,shop,bag,mail")
	if err != nil {
		t.Fatal(err)
	}
	r := reader{client: toolFixture{t: t, taskErr: &majsoul.RPCError{Method: catalog.FetchDailyTask, Code: 42}}, balanceErr: majsoul.ErrAccount}
	emitted := 0
	report := r.collect(t.Context(), plan, func() bool { return emitted == 3 }, func(queryResult) { emitted++ })
	rows := report.Results
	if emitted != 4 || rows[0].Data != nil || !strings.Contains(rows[0].Error, "42") || rows[1].Error == "" || rows[2].Data == nil || rows[3].Data != nil || rows[3].Error == "" {
		t.Fatal("single RPC error, balance failure or disconnect mishandled")
	}
}

package desktop

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lobby"
	"github.com/yueli-games/majsoul-go/lq"
	"google.golang.org/protobuf/proto"
)

// Bind the SDK's generated services to a local ledger. No socket, real
// credentials or game action is involved.
type rewardFixture struct {
	t                                       *testing.T
	profile                                 majsoul.Profile
	claimed, playing, paid                  bool
	bought                                  uint32
	grants, writes                          []string
	checks, profiles, revives, games, shops int
	fault                                   string
}

func (f *rewardFixture) MonthTicket(context.Context) (majsoul.MonthTicket, error) {
	v := majsoul.MonthTicket{ID: 2010, ExpiresAt: ticketTime(250000)}
	if f.paid {
		v.LastClaimedAt = ticketTime(162000)
	}
	return v, nil
}
func (*rewardFixture) ServerTime(context.Context) (time.Time, error) { return ticketTime(162000), nil }
func (f *rewardFixture) Profile(context.Context) (majsoul.Profile, error) {
	f.profiles++
	p := f.profile
	if f.fault == "account changed" {
		p.AccountID++
	}
	return p, nil
}
func (f *rewardFixture) ReviveCoin(context.Context) (majsoul.ReviveCoin, error) {
	f.revives++
	return majsoul.ReviveCoin{Claimed: f.claimed}, nil
}
func (f *rewardFixture) Shop(context.Context) (majsoul.Shop, error) {
	f.shops++
	return majsoul.Shop{Goods: []majsoul.Good{{ID: 2}, {ID: 4, Bought: f.bought}}}, nil
}
func (f *rewardFixture) Queries() lobby.Queries {
	return lobby.BindQueries(func(_ context.Context, name string, _, res proto.Message) error {
		if name != catalog.FetchGamingInfo {
			f.t.Fatalf("unexpected query %s", name)
		}
		f.games++
		if f.fault == "game check unavailable" {
			return majsoul.ErrDisconnected
		}
		if f.playing {
			res.(*lq.ResFetchGamingInfo).GameInfo = &lq.GameConnectInfo{GameUuid: "example"}
		}
		return nil
	})
}
func (f *rewardFixture) Actions(names ...string) (lobby.Actions, error) {
	f.grants = append(f.grants, names...)
	return lobby.BindActions(func(_ context.Context, name string, req, res proto.Message) error {
		f.writes = append(f.writes, name)
		if !slices.Contains(names, name) || f.checks != len(f.writes) {
			f.t.Fatalf("unchecked write %s", name)
		}
		switch name {
		case catalog.PayMonthTicket:
			f.paid = true
			receipt := res.(*lq.ResPayMonthTicket)
			receipt.ResourceId, receipt.ResourceCount = 2, 60
		case catalog.BuyFromZHP:
			goods := req.(*lq.ReqBuyFromZHP)
			if goods.GoodsId != 4 || goods.Count != 1 || f.shops != int(f.bought)+1 {
				f.t.Fatal("unexpected purchase or stale shelf")
			}
			f.bought++
			f.profile.Copper -= price
			switch f.fault {
			case "lost purchase receipt":
				return context.DeadlineExceeded
			case "wrong price":
				f.profile.Copper++
			case "game started":
				f.playing = true
			case "rank changed":
				f.profile.FourPlayer.ID = 10501
			}
		case catalog.GainReviveCoin:
			f.claimed = true
			f.profile.Copper += amount
			switch f.fault {
			case "lost revive receipt":
				return majsoul.ErrDisconnected
			case "revive amount mismatch":
				f.profile.Copper--
			case "unconfirmed revive":
				f.claimed = false
			}
		default:
			f.t.Fatalf("unexpected operation %s", name)
		}
		return nil
	}), nil
}

func TestSDKRewards(t *testing.T) {
	const buy, claim, month = catalog.BuyFromZHP, catalog.GainReviveCoin, catalog.PayMonthTicket
	for _, tc := range []struct {
		name       string
		balance    uint32
		buy, month bool
		writes     []string
		ok         bool
	}{
		{"revive only", 12000, false, false, []string{claim}, true},
		{"disabled purchase", 34000, false, false, nil, true},
		{"month and multiple purchases", 34000, true, true, []string{month, buy, buy, claim}, true},
		{"bad catalog", 34000, true, false, nil, false},
		{"lost purchase receipt", 34000, true, false, []string{buy}, false},
		{"wrong price", 34000, true, false, []string{buy}, false},
		{"account changed", 34000, true, false, []string{buy}, false},
		{"paused after purchase", 34000, true, false, []string{buy}, false},
		{"game started", 34000, true, false, []string{buy}, false},
		{"game check unavailable", 34000, true, true, []string{month}, false},
		{"rank changed", 34000, true, false, []string{buy}, false},
		{"lost revive receipt", 12000, false, false, []string{claim}, false},
		{"revive amount mismatch", 12000, false, false, []string{claim}, false},
		{"unconfirmed revive", 12000, false, false, []string{claim}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &rewardFixture{t: t, fault: tc.name, profile: majsoul.Profile{AccountID: 42, Copper: tc.balance, FourPlayer: majsoul.Level{ID: 10401}}}
			var balances []int
			plan := rewardPlan{buy: tc.buy, month: tc.month, beforeWrite: func() error {
				f.checks++
				if tc.name == "paused after purchase" && f.bought > 0 {
					return errors.New("paused")
				}
				return nil
			}, observe: func(v Snapshot) { balances = append(balances, v.Balance) }, checkShop: func(context.Context) error {
				if tc.name == "bad catalog" {
					return errors.New("hash changed")
				}
				return nil
			}}
			_, err := plan.run(t.Context(), f, fromProfile(f.profile, false))
			want := []string{claim}
			if tc.buy {
				want = append(want, buy)
			}
			if tc.month {
				want = append(want, month)
			}
			if (err == nil) != tc.ok || !slices.Equal(f.grants, want) || !slices.Equal(f.writes, tc.writes) {
				t.Fatalf("grants=%v writes=%v err=%v", f.grants, f.writes, err)
			}
			if tc.ok && (f.profiles != len(f.writes) || f.revives != f.profiles || f.games != f.profiles || len(balances) != f.profiles) {
				t.Fatal("missing post-write verification", balances)
			}
			if tc.month && tc.ok && !slices.Equal(balances, []int{34000, 19000, 4000, 22000}) {
				t.Fatal("wrong confirmed balances", balances)
			}
		})
	}
}

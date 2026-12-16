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
	shelf                                   []majsoul.Good
	bought                                  []uint32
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
	return majsoul.Shop{Goods: slices.Clone(f.shelf)}, nil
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
			if goods.Count != 1 || f.shops != len(f.bought)+1 {
				f.t.Fatal("unexpected purchase or stale shelf")
			}
			row := slices.IndexFunc(f.shelf, func(g majsoul.Good) bool { return g.ID == goods.GoodsId })
			meta := shopGoods[uint64(goods.GoodsId)]
			if row < 0 || goods.GoodsId > 16 || f.shelf[row].Bought >= uint32(meta.Limit) || f.profile.Copper < uint32(meta.Price) {
				f.t.Fatal("invalid gift purchase", goods)
			}
			f.shelf[row].Bought++
			f.bought = append(f.bought, goods.GoodsId)
			f.profile.Copper -= uint32(meta.Price)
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
			f := &rewardFixture{t: t, fault: tc.name, shelf: []majsoul.Good{{ID: 2}, {ID: 4}}, profile: majsoul.Profile{AccountID: 42, Copper: tc.balance, FourPlayer: majsoul.Level{ID: 10401}}}
			var balances []int
			plan := rewardPlan{gifts: giftPolicy{green: tc.buy}, month: tc.month, beforeWrite: func() error {
				f.checks++
				if tc.name == "paused after purchase" && len(f.bought) > 0 {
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
			for _, id := range f.bought {
				if id != 4 {
					t.Fatal("wrong green gift", id)
				}
			}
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

// Exercise the same typed SDK actions as a scheduled run. The ledger
// includes partial stock, unrelated jewels and deliberately shuffled rows.
func TestSDKGiftOrderAndBalances(t *testing.T) {
	both := giftPolicy{green: true, blue: true}
	green, blue := giftPolicy{green: true}, giftPolicy{blue: true}
	for _, tc := range []struct {
		name     string
		policy   giftPolicy
		start    uint32
		shelf    []majsoul.Good
		want     []uint32
		balances []int
		wantErr  error
	}{
		{"two green", green, 44000, []majsoul.Good{{ID: 1}, {ID: 4}}, []uint32{4, 4}, []int{29000, 14000, 32000}, nil},
		{"green only skips blue", green, 89000, []majsoul.Good{{ID: 12}, {ID: 3}, {ID: 7}}, []uint32{3, 3, 3, 3, 7}, []int{74000, 59000, 44000, 29000, 14000, 32000}, nil},
		{"two colors", both, 119000, []majsoul.Good{{ID: 1}, {ID: 12}, {ID: 4, Bought: 3}, {ID: 17}}, []uint32{12, 4, 1}, []int{44000, 29000, 14000, 32000}, nil},
		{"finish each kind", both, 269000, []majsoul.Good{{ID: 8}, {ID: 10}, {ID: 1}, {ID: 12}}, []uint32{12, 12, 10, 8, 8}, []int{194000, 119000, 44000, 29000, 14000, 32000}, nil},
		{"blue shelf exhausted", both, 164000, []majsoul.Good{{ID: 5}, {ID: 11, Bought: 1}, {ID: 6}}, []uint32{11, 6, 6, 6, 6, 5}, []int{89000, 74000, 59000, 44000, 29000, 14000, 32000}, nil},
		{"blue only within threshold", blue, 92999, []majsoul.Good{{ID: 16}, {ID: 4}}, []uint32{16}, []int{17999, 35999}, nil},
		{"blue only exact threshold", blue, 93000, []majsoul.Good{{ID: 16}, {ID: 4}}, nil, nil, nil},
		{"blue only cannot afford", blue, 44000, []majsoul.Good{{ID: 12}, {ID: 4}}, nil, nil, nil},
		{"already low and green disabled", blue, 16000, nil, nil, []int{34000}, nil},
		{"short on green no partial spend", both, 119000, []majsoul.Good{{ID: 12}, {ID: 1, Bought: 3}, {ID: 21}}, nil, nil, errGiftStock},
		{"no enabled stock", green, 44000, []majsoul.Good{{ID: 14}, {ID: 5, Bought: 4}, {ID: 23}}, nil, nil, errGiftStock},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &rewardFixture{t: t, shelf: tc.shelf, profile: majsoul.Profile{AccountID: 42, Copper: tc.start, FourPlayer: majsoul.Level{ID: 10401}}}
			var got []int
			p := rewardPlan{gifts: tc.policy, beforeWrite: func() error { f.checks++; return nil }, checkShop: func(context.Context) error { return nil }, observe: func(a Snapshot) { got = append(got, a.Balance) }}
			_, err := p.run(t.Context(), f, fromProfile(f.profile, false))
			if !errors.Is(err, tc.wantErr) || !slices.Equal(f.bought, tc.want) || !slices.Equal(got, tc.balances) || f.claimed != (len(tc.balances) > 0) {
				t.Fatalf("purchases=%v balances=%v claimed=%t err=%v", f.bought, got, f.claimed, err)
			}
			if len(f.writes) != len(tc.balances) || f.profiles != len(f.writes) || f.games != f.profiles || f.revives != f.profiles {
				t.Fatal("unexpected write or missing confirmation", f.writes)
			}
		})
	}
}

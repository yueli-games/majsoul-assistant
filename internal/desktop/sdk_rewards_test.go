package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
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
	mailFixture
	t                                       *testing.T
	profile                                 majsoul.Profile
	claimed, playing, paid                  bool
	noTicket                                bool
	coinError                               error
	shelf                                   []majsoul.Good
	bought                                  []uint32
	grants, writes                          []string
	checks, profiles, revives, games, shops int
	fault                                   string
	checkShop                               func(context.Context) error
}

func (f *rewardFixture) verifyShop(ctx context.Context) error {
	if f.checkShop != nil {
		return f.checkShop(ctx)
	}
	return nil
}

func testProfile(copper uint32) majsoul.Profile {
	return majsoul.Profile{AccountID: 42, Copper: copper, CopperKnown: true,
		FourPlayer: majsoul.Level{ID: 10401}, FourPlayerPresent: true,
		ThreePlayer: majsoul.Level{ID: 20301}, ThreePlayerPresent: true}
}

func (f *rewardFixture) Wallet() majsoul.Wallet {
	return majsoul.Wallet{Copper: f.profile.Copper, Known: f.profile.CopperKnown}
}

func (f *rewardFixture) CheckWriteVersion(context.Context) error {
	if f.fault == "unknown protocol" {
		return majsoul.ErrWriteVersion
	}
	return nil
}
func (f *rewardFixture) MonthTicket(context.Context) (majsoul.MonthTicket, error) {
	if f.noTicket {
		return majsoul.MonthTicket{}, nil
	}
	v := majsoul.MonthTicket{ID: 2010, ExpiresAt: ticketTime(250000)}
	if f.fault == "month without product ID" {
		v.ID = 0
	}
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
			if _, ok := req.(*lq.ReqCommon); !ok || proto.Size(req) != 0 {
				f.t.Fatal("payMonthTicket must use the empty SDK request")
			}
			f.paid = true
			receipt := res.(*lq.ResPayMonthTicket)
			receipt.ResourceId, receipt.ResourceCount = 100001, 60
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
		case catalog.TakeAttachmentFromMail:
			return f.takeMail(req.(*lq.ReqTakeAttachment).MailId)
		case catalog.GainReviveCoin:
			if f.coinError != nil {
				return f.coinError
			}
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

// Simulate a wallet push arriving during the first status query after
// a receipt. Only the server can confirm the debit or credit.
type delayedWallet struct {
	*rewardFixture
	reported uint32
}

func (f *delayedWallet) Wallet() majsoul.Wallet {
	return majsoul.Wallet{Copper: f.reported, Known: true}
}

func (f *delayedWallet) Profile(ctx context.Context) (majsoul.Profile, error) {
	p, err := f.rewardFixture.Profile(ctx)
	p.Copper = f.reported
	return p, err
}

func (f *delayedWallet) ReviveCoin(ctx context.Context) (majsoul.ReviveCoin, error) {
	f.reported = f.profile.Copper
	return f.rewardFixture.ReviveCoin(ctx)
}

func TestDelayedBalanceAfterGiftAndRevive(t *testing.T) {
	f := &delayedWallet{reported: 44000, rewardFixture: &rewardFixture{
		t: t, noTicket: true, shelf: []majsoul.Good{{ID: 4}},
		profile: testProfile(44000),
	}}
	m := Manager{t.TempDir()}
	var balances []int
	p := m.rewards(Settings{AutoBuyGifts: true, MonthTicket: true}, func() error { f.checks++; return nil },
		func(s Snapshot) error { balances = append(balances, s.balance()); return nil })

	_, err := p.runFresh(t.Context(), f, Snapshot{accountID: 42})
	if err != nil || !f.claimed || !slices.Equal(balances, []int{44000, 29000, 14000, 32000}) ||
		!slices.Equal(f.writes, []string{catalog.BuyFromZHP, catalog.BuyFromZHP, catalog.GainReviveCoin}) {
		t.Fatalf("balances=%v actions=%v err=%v", balances, f.writes, err)
	}
}

func TestNoPassDoesNotAffectReviveResult(t *testing.T) {
	for _, tc := range []struct {
		name             string
		fail             error
		claimed, wantErr bool
	}{
		{"claimed", nil, true, false},
		{"already collected", &majsoul.RPCError{Method: catalog.GainReviveCoin, Code: 2001}, true, false},
		{"over limit", &majsoul.RPCError{Method: catalog.GainReviveCoin, Code: 2002}, false, true},
		{"unknown rejection", &majsoul.RPCError{Method: catalog.GainReviveCoin, Code: 99}, false, true},
		{"wrong method", &majsoul.RPCError{Method: catalog.PayMonthTicket, Code: 2002}, false, true},
		{"lost reply", majsoul.ErrDisconnected, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &rewardFixture{t: t, noTicket: true, coinError: tc.fail,
				profile: testProfile(12000)}
			m := Manager{t.TempDir()}
			p := m.rewards(Settings{MonthTicket: true}, func() error { f.checks++; return nil }, m.cacheAccount)
			var status []ticketInfo
			p.observeTicket = func(v ticketInfo) { status = append(status, v) }
			msg, err := p.runFresh(t.Context(), f, Snapshot{accountID: 42})
			if (err != nil) != tc.wantErr || !slices.Equal(f.writes, []string{catalog.GainReviveCoin}) ||
				len(status) != 1 || status[0].Active || status[0].Claimed || m.accountView().Claimed != tc.claimed {
				t.Fatalf("status=%+v writes=%v result=%q err=%v", status, f.writes, msg, err)
			}
			if strings.Contains(msg, "月卡") || (err == nil && (msg == "" || strings.Contains(msg, "Lobby."))) {
				t.Fatalf("missing pass leaked into reward result or no usable status: %q", msg)
			}
		})
	}
}

func TestReviveRejectedAfterConfirmedPurchase(t *testing.T) {
	m := Manager{t.TempDir()}
	f := &rewardFixture{t: t, noTicket: true, shelf: []majsoul.Good{{ID: 4}},
		profile:   testProfile(44000),
		coinError: &majsoul.RPCError{Method: catalog.GainReviveCoin, Code: 2002}}
	p := m.rewards(Settings{MonthTicket: true, AutoBuyGifts: true}, func() error { f.checks++; return nil }, m.cacheAccount)

	text, err := p.runFresh(t.Context(), f, Snapshot{accountID: 42})
	want := []string{catalog.BuyFromZHP, catalog.BuyFromZHP, catalog.GainReviveCoin}
	if !errors.Is(err, errReviveRefused) || m.accountView().BalanceKnown || !slices.Equal(f.writes, want) || !strings.Contains(text, formatCoins(30000)) ||
		strings.Contains(text, "月卡") || strings.Contains(text, "2002") || m.accountView().Claimed {
		t.Fatalf("writes=%v result=%q err=%v", f.writes, text, err)
	}
	b, err := m.giftBudget(42, ticketTime(162000))
	if err != nil || b.Spent != 30000 || b.Pending != 0 {
		t.Fatal("confirmed spending must survive a rejected claim", b, err)
	}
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
		{"direct claim with gift purchasing disabled", 16000, false, false, []string{claim}, true},
		{"month and multiple purchases", 34000, true, true, []string{month, buy, buy, claim}, true},
		{"month without product ID", 34000, true, true, []string{month, buy, buy, claim}, true},
		{"bad catalog", 34000, true, false, nil, false},
		{"unknown protocol", 34000, true, false, nil, false},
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
			f := &rewardFixture{t: t, fault: tc.name, shelf: []majsoul.Good{{ID: 2}, {ID: 4}}, profile: testProfile(tc.balance)}
			var balances []int
			plan := rewardPlan{manager: Manager{t.TempDir()}, buy: tc.buy, month: tc.month, beforeWrite: func() error {
				f.checks++
				if tc.name == "paused after purchase" && len(f.bought) > 0 {
					return errors.New("paused")
				}
				return nil
			}, observe: func(v Snapshot) error { balances = append(balances, v.balance()); return nil }}
			f.checkShop = func(context.Context) error {
				if tc.name == "bad catalog" {
					return errors.New("hash changed")
				}
				return nil
			}
			_, err := plan.run(t.Context(), f, fromProfile(f.profile, majsoul.GameIdle, f.Wallet()))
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
	for _, tc := range []struct {
		name     string
		start    uint32
		shelf    []majsoul.Good
		want     []uint32
		balances []int
		wantErr  error
	}{
		{"two green", 44000, []majsoul.Good{{ID: 1}, {ID: 4}}, []uint32{4, 4}, []int{29000, 14000, 32000}, nil},
		{"finish green before changing family", 89000, []majsoul.Good{{ID: 12, Bought: 2}, {ID: 3}, {ID: 7}}, []uint32{3, 3, 3, 3, 7}, []int{74000, 59000, 44000, 29000, 14000, 32000}, nil},
		{"two colors", 119000, []majsoul.Good{{ID: 1}, {ID: 12}, {ID: 4, Bought: 3}, {ID: 17}}, []uint32{12, 4, 1}, []int{44000, 29000, 14000, 32000}, nil},
		{"blue priority at cap", 164000, []majsoul.Good{{ID: 8}, {ID: 10}, {ID: 1}, {ID: 12}}, []uint32{12, 12}, []int{89000, 14000, 32000}, nil},
		{"finish each kind", 167999, []majsoul.Good{{ID: 8}, {ID: 10}, {ID: 1}, {ID: 12, Bought: 1}}, []uint32{12, 10}, []int{92999, 17999, 35999}, nil},
		{"too high at cap", 168000, []majsoul.Good{{ID: 8}, {ID: 10}, {ID: 1}, {ID: 12}}, nil, nil, nil},
		{"beyond cap", 269000, []majsoul.Good{{ID: 8}, {ID: 10}, {ID: 1}, {ID: 12}}, nil, nil, nil},
		{"blue shelf exhausted", 164000, []majsoul.Good{{ID: 5}, {ID: 11, Bought: 1}, {ID: 6}}, []uint32{11, 6, 6, 6, 6, 5}, []int{89000, 74000, 59000, 44000, 29000, 14000, 32000}, nil},
		{"buy remaining green", 92999, []majsoul.Good{{ID: 16}, {ID: 4}}, []uint32{16, 4}, []int{17999, 2999, 20999}, nil},
		{"not enough for blue", 44000, []majsoul.Good{{ID: 12}, {ID: 4}}, []uint32{4, 4}, []int{29000, 14000, 32000}, nil},
		{"direct when below cheapest", 14000, nil, nil, []int{32000}, nil},
		{"short on green no partial spend", 119000, []majsoul.Good{{ID: 12}, {ID: 1, Bought: 3}, {ID: 21}}, nil, nil, errGiftStock},
		{"no affordable stock", 44000, []majsoul.Good{{ID: 14}, {ID: 5, Bought: 4}, {ID: 23}}, nil, nil, errGiftStock},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &rewardFixture{t: t, shelf: tc.shelf, profile: testProfile(tc.start)}
			var got []int
			p := rewardPlan{manager: Manager{t.TempDir()}, buy: true, beforeWrite: func() error { f.checks++; return nil }, observe: func(a Snapshot) error { got = append(got, a.balance()); return nil }}
			_, err := p.run(t.Context(), f, fromProfile(f.profile, majsoul.GameIdle, f.Wallet()))
			if !errors.Is(err, tc.wantErr) || !slices.Equal(f.bought, tc.want) || !slices.Equal(got, tc.balances) || f.claimed != (len(tc.balances) > 0) {
				t.Fatalf("purchases=%v balances=%v claimed=%t err=%v", f.bought, got, f.claimed, err)
			}
			if len(f.writes) != len(tc.balances) || f.profiles != len(f.writes) || f.games != f.profiles || f.revives != f.profiles {
				t.Fatal("unexpected write or missing confirmation", f.writes)
			}
		})
	}
}

// The two entry points share only the local account directory. Deliberately
// change balances between runs to ensure neither relies on the previous plan.
func TestManualAndScheduledGiftLimit(t *testing.T) {
	m := Manager{t.TempDir()}
	s := Settings{AutoBuyGifts: true}
	run := func(manual bool, balance uint32, fault string, bought int, claimed, wantErr bool) {
		t.Helper()
		f := &rewardFixture{t: t, fault: fault, profile: testProfile(balance), shelf: []majsoul.Good{{ID: 12}, {ID: 4}}}
		p := m.rewards(s, func() error { f.checks++; return nil }, m.cacheAccount)

		var err error
		if manual {
			_, err = p.runFresh(t.Context(), f, Snapshot{accountID: 42, wallet: majsoul.Wallet{Known: true, Copper: 999999}, Claimed: true})
		} else {
			_, err = p.run(t.Context(), f, fromProfile(f.profile, majsoul.GameIdle, f.Wallet()))
		}
		if (err != nil) != wantErr || len(f.bought) != bought || f.claimed != claimed || (!claimed && len(f.writes) != bought) {
			t.Fatalf("manual=%v balance=%d purchases=%v claimed=%t writes=%v err=%v", manual, balance, f.bought, f.claimed, f.writes, err)
		}
	}
	run(true, 119000, "game started", 1, false, true)
	// The manual run spent 75,000 before the new game interrupted it.
	run(false, 93000, "", 0, false, false)
	run(false, 92999, "", 1, true, false)
	// A new manual run can no longer spend even a green gift's price.
	run(true, 18000, "", 0, false, false)
	run(true, 17999, "", 0, true, false)
	b, err := m.giftBudget(42, ticketTime(162000))
	if err != nil || b.Spent != giftDailyLimit || b.Pending != 0 {
		t.Fatal(b, err)
	}
}

func TestRunFreshChecksBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		claimed, playing, wantErr bool
	}{
		{"already claimed", true, false, false},
		{"game active", false, true, true},
		{"game check unavailable", false, false, true},
		{"account changed", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &rewardFixture{t: t, fault: tc.name, claimed: tc.claimed, playing: tc.playing, profile: testProfile(44000)}
			m := Manager{t.TempDir()}
			p := m.rewards(Settings{AutoBuyGifts: true}, func() error { t.Fatal("stale account caused a write"); return nil }, m.cacheAccount)
			f.checkShop = func(context.Context) error { t.Fatal("unexpected purchase preflight"); return nil }
			_, err := p.runFresh(t.Context(), f, testAccount(12000))
			if (err != nil) != tc.wantErr || len(f.writes) != 0 || f.profiles != 1 || f.shops != 0 {
				t.Fatal(f.writes, err)
			}
			if tc.claimed && (!m.accountView().Claimed || m.accountView().Balance != 44000) {
				t.Fatal("claim was not reflected in the wallet")
			}
		})
	}
}

func TestUnconfirmedOrderCannotBeRepeated(t *testing.T) {
	m := Manager{t.TempDir()}
	for _, fault := range []string{"lost purchase receipt", ""} {
		f := &rewardFixture{t: t, fault: fault, profile: testProfile(44000), shelf: []majsoul.Good{{ID: 4}}}
		p := m.rewards(Settings{AutoBuyGifts: true}, func() error { f.checks++; return nil }, m.cacheAccount)

		_, err := p.runFresh(t.Context(), f, Snapshot{accountID: 42})
		if err == nil || f.claimed || (fault != "" && len(f.writes) != 1) || (fault == "" && (f.shops != 0 || len(f.writes) != 0)) {
			t.Fatal(f.writes, err)
		}
	}
}

type resetRewardFixture struct{ *rewardFixture }

func (*resetRewardFixture) ServerTime(context.Context) (time.Time, error) {
	return ticketTime(162000 - 1), nil
}

func TestStopsBeforeGiftOrderAtGameDayBoundary(t *testing.T) {
	m := Manager{t.TempDir()}
	f := &resetRewardFixture{&rewardFixture{t: t, profile: testProfile(44000), shelf: []majsoul.Good{{ID: 4}}}}
	p := m.rewards(Settings{AutoBuyGifts: true}, func() error { f.checks++; return nil }, m.cacheAccount)
	f.checkShop = func(context.Context) error { t.Fatal("unexpected purchase preflight"); return nil }
	ctx, cancel := context.WithTimeout(t.Context(), rewardTimeout)
	defer cancel()
	_, err := p.runFresh(ctx, f, Snapshot{accountID: 42})
	if err == nil || f.shops != 0 || len(f.writes) != 0 {
		t.Fatal("attempted purchase near reset", err)
	}
}

package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lq"
)

func TestReviveRefreshFollowsGameOnSameConnection(t *testing.T) {
	m := Manager{t.TempDir()}
	s := newPathSession(t, 12000)
	s.initial.Game = majsoul.GamePlaying
	q := s.parked(m)
	plan, e := selectTools("revive,month")
	if e != nil {
		t.Fatal(e)
	}
	for i, tc := range []struct {
		info                     *lq.GameConnectInfo
		known, playing, eligible bool
	}{
		{nil, true, false, true},
		{&lq.GameConnectInfo{GameUuid: "synthetic"}, true, true, false},
		{&lq.GameConnectInfo{}, false, false, false},
		{&lq.GameConnectInfo{Location: "test"}, false, false, false},
		{nil, true, false, true},
	} {
		s.game = tc.info
		got, e := q.query(t.Context(), plan, false, nil)
		if e != nil {
			t.Fatal(e)
		}
		coins, ok := got.Results[0].Data.(coinInfo)
		view := m.accountView()
		if !ok || got.GameKnown != tc.known || view.GameKnown != tc.known || got.Playing != tc.playing ||
			view.Playing != tc.playing || coins.EligibleWithoutBuying != tc.eligible || s.games != i+1 || len(s.writes) != 0 {
			t.Fatalf("wrong eligibility on refresh %d, queries=%d", i, s.games)
		}
	}
}

func TestAmbiguousGameBlocksAllWrites(t *testing.T) {
	for _, info := range []*lq.GameConnectInfo{{}, {Location: "test"}, {GameUuid: "synthetic"}} {
		eachEntry(t, func(t *testing.T, m Manager, tick bool) {
			s := newPathSession(t, 44000)
			s.initial.Game = majsoul.GameStateOf(info)
			s.game = info
			_, err := s.run(m, tick, Settings{AutoBuyGifts: true, MonthTicket: true})
			if err == nil || len(s.writes) != 0 || s.shops != 0 || m.accountView().coins().EligibleWithoutBuying {
				t.Fatal("incomplete or active game must block all writes")
			}
		})
	}
}

func TestOrderChecksExactStockDelta(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		before, after, orders int
	}{
		{"one sold", 4, 3, 2},
		{"drop", 4, 1, 1},
		{"vanish", 4, -1, 1},
		{"sold out", 1, 0, 2},
		{"removed when exhausted", 1, -1, 2},
		{"increased", 2, 4, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newPathSession(t, 44000)
			s.shelf[0].Bought = uint32(4 - tc.before)
			s.onRead = func(method string) {
				if method == catalog.FetchShopInfo && len(s.bought) == 1 {
					if tc.after < 0 {
						s.shelf = s.shelf[1:]
					} else {
						s.shelf[0].Bought = uint32(4 - tc.after)
					}
				}
			}
			m := Manager{t.TempDir()}
			_, err := s.run(m, false, Settings{AutoBuyGifts: true})
			b, e := m.giftBudget(42, ticketTime(162000))
			if (err == nil) != (tc.orders == 2) || len(s.bought) != tc.orders || s.claimed != (tc.orders == 2) || e != nil || b.Pending != 0 || b.Spent != greenPrice*tc.orders {
				t.Fatal("wrong stock decision", s.writes, err, e)
			}
		})
	}
}

func TestPreviewUsesExecutionAllowance(t *testing.T) {
	for _, tc := range []struct {
		balance, spent, expected int
		impossible               bool
	}{
		{164000, 0, 150000, false}, {167999, 0, 150000, false}, {168000, 0, 0, true},
		{164000, 15000, 0, true}, {152999, 15000, 135000, false}, {153000, 15000, 0, true},
		{44000, 120000, 30000, false}, {44000, 135000, 0, true}, {17999, 150000, 0, false},
	} {
		m := Manager{t.TempDir()}
		s := newPathSession(t, tc.balance)
		if err := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), Settings{AutoBuyGifts: true}); err != nil {
			t.Fatal(err)
		}
		if tc.spent != 0 {
			b, e := m.giftBudget(42, ticketTime(162000))
			if e != nil {
				t.Fatal(e)
			}
			b.Spent = tc.spent
			if e = jsonSave(b.path, b.giftUsage); e != nil {
				t.Fatal(e)
			}
		}
		r := reader{manager: m, account: s.initial, client: s}
		info, e := readCoins(t.Context(), &r)
		if e != nil {
			t.Fatal(e)
		}
		c := info.(coinInfo)
		spend, e := c.purchasePreview()
		if errors.Is(e, errGiftLimit) != tc.impossible || e != nil && !tc.impossible || spend != tc.expected || s.shops != 0 || len(s.writes) != 0 {
			t.Fatal(tc, spend, e)
		}
	}
	unknown := testAccount(164000).coins()
	if _, err := unknown.purchasePreview(); !errors.Is(err, errAllowanceUnknown) {
		t.Fatal("unknown allowance advertised")
	}
	impossible := testAccount(168000).coins()
	if _, err := impossible.purchasePreview(); !errors.Is(err, errGiftLimit) {
		t.Fatal("absolute cap ignored")
	}
}

func TestTransactionSurvivesHistoryFailure(t *testing.T) {
	eachEntry(t, func(t *testing.T, m Manager, tick bool) {
		s := newPathSession(t, 12000)
		if e := os.Mkdir(filepath.Join(m.Dir, "desktop-log.json"), 0700); e != nil {
			t.Fatal(e)
		}
		text, err := s.run(m, tick, Settings{})
		if !errors.Is(err, errHistorySave) || text == "" || !m.accountView().Claimed || len(s.writes) != 1 || s.writes[0] != catalog.GainReviveCoin {
			t.Fatal("lost receipt or repeated action after history failure", err)
		}
	})
}

func TestViewFailureStopsBeforeNextWrite(t *testing.T) {
	eachEntry(t, func(t *testing.T, m Manager, tick bool) {
		s := newPathSession(t, 44000)
		s.onRead = func(method string) {
			if method == catalog.FetchReviveCoinInfo && len(s.bought) == 1 {
				path := filepath.Join(m.Dir, "desktop-account-view.json")
				if e := os.Remove(path); e != nil {
					t.Fatal(e)
				}
				if e := os.Mkdir(path, 0700); e != nil {
					t.Fatal(e)
				}
			}
		}
		_, err := s.run(m, tick, Settings{AutoBuyGifts: true})
		b, e := m.giftBudget(42, ticketTime(162000))
		if !errors.Is(err, errViewSave) || e != nil || b.Spent != greenPrice || b.Pending != 0 || len(s.writes) != 1 || lastRun(m).OK {
			t.Fatal("continued after summary failure or lost confirmed expense", err, e)
		}
	})
}

func TestTicketServerClockAndReceipt(t *testing.T) {
	const reset = uint64(162000)
	for _, tc := range []struct {
		name                 string
		start, paid, checked uint64
		resource, count      uint32
		success, reset       bool
	}{
		{"same second", reset, reset, reset, 100001, 60, true, false},
		{"wrong currency", reset, reset, reset, 100002, 60, false, false},
		{"unknown currency", reset, reset, reset, 4294967294, 60, false, false},
		{"wrong amount", reset, reset, reset, 100001, 325, false, false},
		{"earlier claim", reset + 2, reset + 1, reset + 3, 100001, 60, false, false},
		{"clock rolled back", reset + 2, reset, reset + 1, 100001, 60, false, false},
		{"future claim", reset, reset + 2, reset + 1, 100001, 60, false, false},
		{"old day confirmed", reset - 1, reset - 1, reset, 100001, 60, true, true},
		{"new day confirmed", reset - 1, reset, reset, 100001, 60, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes, observed := 0, 0
			c := ticketFixture{
				ticket: func() (majsoul.MonthTicket, error) {
					v := majsoul.MonthTicket{ExpiresAt: ticketTime(reset + 86400)}
					if writes > 0 {
						v.LastClaimedAt = ticketTime(tc.paid)
					}
					return v, nil
				},
				clock: func() (time.Time, error) {
					if writes > 0 {
						return ticketTime(tc.checked), nil
					}
					return ticketTime(tc.start), nil
				},
			}
			msg, got, err := claimMonthTicket(t.Context(), c, func(context.Context) (*lq.ResPayMonthTicket, error) {
				writes++
				return &lq.ResPayMonthTicket{ResourceId: tc.resource, ResourceCount: tc.count}, nil
			}, nil, func(v ticketInfo) {
				observed++
				if v.Claimed != (tc.paid >= reset) || v.ServerTime != tc.checked {
					t.Fatal("incorrect current-day status", v)
				}
			})
			if writes != 1 || got.paid != tc.success || got.crossedReset != tc.reset || (err == nil) != tc.success ||
				(msg != "") != tc.success || (observed == 1) != tc.success {
				t.Fatal("wrong receipt classification", got, err)
			}
		})
	}
}

func TestMonthCacheUsesElapsedServerDay(t *testing.T) {
	server := ticketTime(161999)
	v := ticketInfo{Active: true, Claimed: true, ServerTime: 161999, Expires: 190000}
	for _, skew := range []time.Duration{-time.Hour, -time.Minute, 0, time.Minute, time.Hour} {
		local := server.Add(skew)
		if !v.current(local, local.Add(900*time.Millisecond)) || v.current(local, local.Add(time.Second)) ||
			v.current(local, local.Add(2*time.Second)) || v.current(local, local.Add(-time.Second)) {
			t.Fatal("local clock determined game day", skew)
		}
	}
	v.ServerTime = 170000
	v.Expires = 170002
	if v.current(server, server.Add(2*time.Second)) || !v.current(server, server.Add(time.Second)) {
		t.Fatal("expiry must use server clock")
	}
}

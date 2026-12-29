package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lobby"
	"github.com/yueli-games/majsoul-go/lq"
	"google.golang.org/protobuf/proto"
)

// Exercise the real manager, manual session, budget and history. The only
// replacement is the game connection: all account and shop data is synthetic.
type pathSession struct {
	*rewardFixture
	collectionReader
	initial      Snapshot
	onRead       func(string)
	game         *lq.GameConnectInfo
	revision     uint64
	declineOrder int
}

func newPathSession(t *testing.T, copper int) *pathSession {
	return &pathSession{
		rewardFixture:    &rewardFixture{t: t, profile: testProfile(uint32(copper)), shelf: []majsoul.Good{{ID: 4}, {ID: 2}}},
		collectionReader: toolFixture{t: t}, initial: testAccount(copper),
	}
}

func (*pathSession) Close() error                    { return nil }
func (*pathSession) Err() error                      { return nil }
func (*pathSession) Done() <-chan struct{}           { return nil }
func (*pathSession) BalanceChanges() <-chan struct{} { return nil }
func (s *pathSession) Wallet() majsoul.Wallet {
	w := s.rewardFixture.Wallet()
	w.Revision = s.revision
	return w
}
func (s *pathSession) read(method string) {
	if s.onRead != nil {
		s.onRead(method)
	}
}
func (s *pathSession) ReviveCoin(ctx context.Context) (majsoul.ReviveCoin, error) {
	s.read(catalog.FetchReviveCoinInfo)
	return s.rewardFixture.ReviveCoin(ctx)
}
func (s *pathSession) Shop(ctx context.Context) (majsoul.Shop, error) {
	s.read(catalog.FetchShopInfo)
	return s.rewardFixture.Shop(ctx)
}
func (s *pathSession) Queries() lobby.Queries {
	return lobby.BindQueries(func(_ context.Context, name string, _, res proto.Message) error {
		if name != catalog.FetchGamingInfo {
			s.t.Fatalf("unexpected %s", name)
		}
		s.games++
		res.(*lq.ResFetchGamingInfo).GameInfo = s.game
		return nil
	})
}
func (s *pathSession) CheckWriteVersion(ctx context.Context) error {
	s.read("version")
	s.checks++
	return s.rewardFixture.CheckWriteVersion(ctx)
}
func (s *pathSession) Actions(names ...string) (lobby.Actions, error) {
	if s.declineOrder > 0 {
		// Model a push that wins the SDK's final gate after reservation.
		s.grants = append(s.grants, names...)
		return lobby.BindActions(func(_ context.Context, name string, req, res proto.Message) error {
			if name != catalog.BuyFromZHP {
				s.t.Fatal("unexpected claim")
			}
			if len(s.bought)+1 == s.declineOrder {
				s.profile.Copper = 180000
				s.revision++
				return majsoul.ErrWalletChanged
			}
			if !slices.Contains(names, name) {
				s.t.Fatal("missing grant")
			}
			s.writes = append(s.writes, name)
			s.bought = append(s.bought, req.(*lq.ReqBuyFromZHP).GoodsId)
			s.shelf[0].Bought++
			s.profile.Copper -= greenPrice
			return nil
		}), nil
	}
	return s.rewardFixture.Actions(names...)
}

func (s *pathSession) parked(m Manager) *readSession {
	s.t.Helper()
	path := filepath.Join(m.Dir, "desktop-login")
	if err := atomic(path, []byte("synthetic login identity")); err != nil {
		s.t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		s.t.Fatal(err)
	}
	q := &readSession{m: m, client: s, account: s.initial, identity: info}
	q.park()
	s.t.Cleanup(q.close)
	return q
}

func (s *pathSession) run(m Manager, scheduled bool, settings Settings) (string, error) {
	s.t.Helper()
	settings.Mode, settings.Start, settings.CatchUp, settings.Enabled = "fixed", "00:00", true, scheduled
	if e := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), settings); e != nil {
		s.t.Fatal(e)
	}
	if scheduled {
		logins := 0
		open := func(ctx context.Context, before func() error) (gameConnection, Snapshot, error) {
			if err := before(); err != nil {
				return nil, Snapshot{}, err
			}
			logins++
			return initialStatus(ctx, s, s.initial)
		}
		text, err := m.runWith("tick", open)
		n := len(s.writes)
		if second, e := m.runWith("tick", open); e != nil || second != "" || logins != 1 || len(s.writes) != n {
			s.t.Fatal("duplicate login or write after scheduled attempt", e)
		}
		return text, err
	}
	q := s.parked(m)
	result, err := q.runNow(s.t.Context(), settings, q.identity, 42)
	return result.message, err
}

func eachEntry(t *testing.T, run func(*testing.T, Manager, bool)) {
	t.Helper()
	for _, name := range []string{"manual", "scheduler"} {
		t.Run(name, func(t *testing.T) { run(t, Manager{t.TempDir()}, name == "scheduler") })
	}
}

func TestBalanceMovesDuringOrder(t *testing.T) {
	for _, tc := range []struct {
		name, when         string
		confirmed, decline int
		sameAmount         bool
	}{
		{"status", catalog.FetchReviveCoinInfo, 0, 0, false},
		{"first shelf", catalog.FetchShopInfo, 0, 0, false},
		{"amount returns", catalog.FetchShopInfo, 0, 0, true},
		{"second shelf", catalog.FetchShopInfo, 1, 0, false},
		{"before first debit", "version", 0, 0, false},
		{"before second debit", "version", 1, 0, false},
		{"gate first", "", 0, 1, false},
		{"gate second", "", 1, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eachEntry(t, func(t *testing.T, m Manager, tick bool) {
				s := newPathSession(t, 44000)
				s.declineOrder = tc.decline
				s.onRead = func(method string) {
					if method == tc.when && len(s.bought) == tc.confirmed {
						if !tc.sameAmount {
							s.profile.Copper = 180000
						}
						s.revision++
					}
				}
				_, err := s.run(m, tick, Settings{AutoBuyGifts: true})
				b, e := m.giftBudget(42, ticketTime(162000))
				if !errors.Is(err, errBalanceChanged) || len(s.writes) != tc.confirmed || len(s.bought) != tc.confirmed ||
					e != nil || b.Pending != 0 || b.Spent != tc.confirmed*greenPrice || lastRun(m).OK ||
					m.accountView().Balance != int(s.profile.Copper) {
					t.Fatalf("stale order writes=%v err=%v budget err=%v", s.writes, err, e)
				}
			})
		})
	}
}

func TestWalletEvidenceAndDefinitiveRejection(t *testing.T) {
	for _, mode := range []string{"missing", "zero", "2002", "change before claim"} {
		t.Run(mode, func(t *testing.T) {
			eachEntry(t, func(t *testing.T, m Manager, tick bool) {
				s := newPathSession(t, 0)
				switch mode {
				case "missing":
					s.initial.wallet.Known = false
					s.profile.CopperKnown = false
				case "2002":
					s.coinError = &majsoul.RPCError{Method: catalog.GainReviveCoin, Code: 2002}
				case "change before claim":
					s.onRead = func(method string) {
						if method == "version" {
							s.profile.Copper = 180000
						}
					}
				}
				_, err := s.run(m, tick, Settings{})
				got := m.accountView().coins()
				if got.EligibleWithoutBuying || lastRun(m).OK != (mode == "zero") {
					t.Fatal("published invalid eligibility", err)
				}
				switch mode {
				case "missing":
					if !errors.Is(err, errBalanceUnknown) || len(s.writes) != 0 || got.BalanceKnown {
						t.Fatal("missing balance treated as zero", err)
					}
				case "zero":
					if err != nil || !got.Claimed || !got.BalanceKnown || got.Balance != amount || !slices.Equal(s.writes, []string{catalog.GainReviveCoin}) {
						t.Fatal("legitimate zero rejected", err)
					}
				case "2002":
					if !errors.Is(err, errReviveRefused) || got.BalanceKnown || len(s.writes) != 1 || got.Claimed {
						t.Fatal("rejected balance retained", err)
					}
				case "change before claim":
					if !errors.Is(err, errBalanceChanged) || len(s.writes) != 0 || got.Balance != 180000 {
						t.Fatal("stale claim", err)
					}
				}
			})
		})
	}
}

func TestMissingLadderCannotLowerRank(t *testing.T) {
	for _, ladder := range []string{"four", "three"} {
		t.Run(ladder, func(t *testing.T) {
			eachEntry(t, func(t *testing.T, m Manager, tick bool) {
				s := newPathSession(t, 44000)
				if ladder == "four" {
					s.initial.Four.ID, s.initial.Three.ID = 10501, 20401
					s.profile.ThreePlayer.ID = 20401
					s.profile.FourPlayer, s.profile.FourPlayerPresent = majsoul.Level{}, false
				} else {
					s.initial.Three.ID = 20501
					s.profile.ThreePlayer, s.profile.ThreePlayerPresent = majsoul.Level{}, false
				}
				_, err := s.run(m, tick, Settings{AutoBuyGifts: true, MonthTicket: tick})
				var expected []string
				if tick {
					expected = []string{catalog.PayMonthTicket}
				}
				v := m.accountView()
				if err == nil || s.shops != 0 || !slices.Equal(s.writes, expected) || verifiedRank(v.Four, v.Three) != 0 ||
					max(v.Four.tier(), v.Three.tier()) != 5 {
					t.Fatal("partial ranks authorized spending", err, s.writes)
				}
				s.profile = testProfile(44000)
				next, e := fetchOwnAccount(t.Context(), s, Snapshot{accountID: 42, Four: v.Four, Three: v.Three})
				if e != nil || verifiedRank(next.Four, next.Three) != 4 {
					t.Fatal("complete profile did not restore ranks", e)
				}
			})
		})
	}
}

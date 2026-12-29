package desktop

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go"
)

func testAccount(balance int) Snapshot {
	f := rewardFixture{profile: testProfile(uint32(balance))}
	return fromProfile(f.profile, majsoul.GameIdle, f.Wallet())
}

func TestPlannedGiftsUsesGiftPriceNotClaimThreshold(t *testing.T) {
	for _, v := range [][2]int{{0, 0}, {14999, 0}, {15000, 1}, {16000, 1}, {17999, 1}, {18000, 1}, {29999, 1}, {30000, 2}, {31000, 2}, {34000, 2}, {44000, 2}, {45000, 3}} {
		spend, err := giftSpend(v[0], giftDailyLimit)
		if err != nil || spend != greenPrice*v[1] {
			t.Fatalf("%d → %d, want %d gifts", v[0], spend, v[1])
		}
	}
}

func TestSpendUntilBelowGiftPriceWithPreflight(t *testing.T) {
	for _, tc := range []struct {
		balance, inventory, wantBuys, wantBalance int
		err                                       bool
	}{
		{14999, 4, 0, 14999, false}, {15000, 4, 1, 0, false}, {15000, 0, 0, 15000, true}, {16000, 4, 1, 1000, false}, {30000, 4, 2, 0, false}, {34000, 4, 2, 4000, false}, {34000, 1, 0, 34000, true},
	} {
		balance, left, requests := tc.balance, tc.inventory, 0
		spend, err := giftSpend(balance, giftDailyLimit)
		if err != nil {
			t.Fatal(err)
		}
		snap, n, e := lowerBalance(testAccount(balance), spend, func() (majsoul.Shop, error) {
			return majsoul.Shop{Goods: []majsoul.Good{{ID: 4, Bought: uint32(4 - left)}}}, nil
		}, func(g gift, _ Snapshot) (Snapshot, error) {
			if g.ID != 4 {
				t.Fatal(g)
			}
			requests++
			left--
			balance -= greenPrice
			return testAccount(balance), nil
		})
		if n != tc.wantBuys || requests != tc.wantBuys || snap.balance() != tc.wantBalance || (e != nil) != tc.err {
			t.Fatalf("%+v: got %+v %d %d %v", tc, snap, n, requests, e)
		}
	}
}
func TestBuyStopsOnUnknown(t *testing.T) {
	requests := 0
	_, n, e := lowerBalance(testAccount(34000), 30000, func() (majsoul.Shop, error) {
		return majsoul.Shop{Goods: []majsoul.Good{{ID: 4}}}, nil
	}, func(g gift, _ Snapshot) (Snapshot, error) { requests++; return Snapshot{}, errors.New("连接中断") })
	if n != 0 || requests != 1 || e == nil || !strings.Contains(e.Error(), "连接中断") {
		t.Fatal(n, requests, e)
	}
}

func TestGiftPurchaseStopsOnStaleShelf(t *testing.T) {
	shop := majsoul.Shop{Goods: []majsoul.Good{{ID: 12, Bought: 1}, {ID: 4}}}
	_, _, err := checkedShelf(shop)
	if err != nil {
		t.Fatal(err)
	}
	s := testAccount(119000)
	requests := 0
	_, n, err := lowerBalance(s, 105000, func() (majsoul.Shop, error) { return shop, nil }, func(g gift, _ Snapshot) (Snapshot, error) {
		requests++
		s.wallet.Copper -= uint32(g.Price)
		return s, nil
	})
	if err == nil || requests != 1 || n != 1 || s.balance() != 44000 {
		t.Fatal(requests, n, s.balance(), err)
	}
}

func TestHomeShowsClaimStateWithoutEstimatingOrders(t *testing.T) {
	now := time.Now()
	a := testAccount(44000)
	if a.coins().EligibleWithoutBuying {
		t.Fatal("wallet is too high to claim directly")
	}
	status := claimLabel(a.view(now), now)
	a.wallet.Copper = 12000
	if !a.coins().EligibleWithoutBuying || status == "" || claimLabel(a.view(now), now) != status {
		t.Fatal("home status should be independent of the order size")
	}
	a.Claimed = true
	if claimLabel(a.view(now), now) != rewardClaimed {
		t.Fatal("missing confirmed claim")
	}
	a.Claimed, a.Game = false, majsoul.GamePlaying
	if claimLabel(a.view(now), now) == status {
		t.Fatal("missing game in progress")
	}
	a.Game, a.Four.ID = majsoul.GameIdle, 10301
	if claimLabel(a.view(now), now) == status {
		t.Fatal("missing rank restriction")
	}
}

func TestGiftDailyAllowanceAndReset(t *testing.T) {
	m := Manager{t.TempDir()}
	reset := time.Date(2026, 12, 16, 21, 0, 0, 0, time.UTC)
	now := reset.Add(-time.Minute)
	b, err := m.giftBudget(42, now)
	if err != nil || b.Spent != 0 {
		t.Fatal(b, err)
	}
	if err := b.reserve(bluePrice, now); err != nil {
		t.Fatal(err)
	}
	if _, err := m.giftBudget(42, now); err == nil {
		t.Fatal("an unconfirmed purchase must block another order after restart")
	}
	if err := b.confirm(164000, 89000); err != nil {
		t.Fatal(err)
	}
	b, err = m.giftBudget(42, now)
	if err != nil || b.Spent != bluePrice {
		t.Fatal(b, err)
	}
	if _, err := m.giftBudget(42, now.Add(-time.Second)); err == nil {
		t.Fatal("clock rollback reset the allowance")
	}
	if other, err := m.giftBudget(43, now); err != nil || other.Spent != 0 {
		t.Fatal("unrelated account lost its allowance", err)
	}
	if err := b.reserve(bluePrice, reset); err == nil {
		t.Fatal("continued a run across reset")
	}
	if err := b.reserve(bluePrice, now); err != nil {
		t.Fatal(err)
	}
	if err := b.confirm(89000, 13999); err == nil {
		t.Fatal("wrong price accepted")
	}
	if _, err := m.giftBudget(42, reset.Add(-time.Second)); err == nil {
		t.Fatal("incorrect debit should stay unconfirmed")
	}
	if next, err := m.giftBudget(42, reset); err != nil || next.Spent != 0 || next.Pending != 0 {
		t.Fatal("daily allowance failed to reset", next, err)
	}
}

func TestGiftSpendRequiresClaimableRemainder(t *testing.T) {
	for used := 0; used <= giftDailyLimit; used += greenPrice {
		left := giftDailyLimit - used
		for _, balance := range []int{0, 14999, 15000, 17999, 18000, 31000, 44000, 164000, 168000, left + 17999, left + 18000, 999999} {
			spend, err := giftSpend(balance, left)
			if balance-left >= amount {
				if !errors.Is(err, errGiftLimit) || spend != 0 {
					t.Fatal("unclaimable order", used, balance, spend, err)
				}
			} else if err != nil || spend > left || spend > balance || spend%greenPrice != 0 ||
				balance-spend >= amount || (spend < left && balance-spend >= greenPrice) {
				t.Fatal("invalid spending plan", used, balance, spend, err)
			}
		}
	}
}

func TestReviewedGiftsMatchFixedCatalog(t *testing.T) {
	var shop majsoul.Shop
	for id := uint32(24); id > 0; id-- {
		shop.Goods = append(shop.Goods, majsoul.Good{ID: id})
	}
	_, stock, err := checkedShelf(shop)
	if err != nil || len(stock) != 16 {
		t.Fatal(stock, err)
	}
	seen := map[uint64]bool{}
	for _, s := range stock {
		id := s.Gift.ID
		if seen[id] || id < 1 || id > 16 || items[s.Gift.Item].Category != 2 || id <= 8 && (s.Left != 4 || s.Gift.Price != 15000) || id > 8 && (s.Left != 2 || s.Gift.Price != 75000) {
			t.Fatal(s)
		}
		seen[id] = true
	}
	if _, _, err := checkedShelf(majsoul.Shop{Goods: []majsoul.Good{{ID: 12, Bought: 3}}}); err == nil {
		t.Fatal("accepted excessive blue purchase count")
	}
}

func TestInvalidGiftLedgerDoesNotRestoreAllowance(t *testing.T) {
	m := Manager{t.TempDir()}
	now := ticketTime(162000)
	b, err := m.giftBudget(42, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range []any{nil, giftUsage{}, giftUsage{Checked: now}, giftUsage{Checked: now, Spent: -greenPrice}, giftUsage{Checked: now, Spent: giftDailyLimit + greenPrice}, giftUsage{Checked: now, Spent: greenPrice - 1}, giftUsage{Checked: now, Pending: 1}} {
		if err := jsonSave(b.path, record); err != nil {
			t.Fatal(err)
		}
		if _, err := m.giftBudget(42, now); err == nil {
			t.Fatal("invalid ledger accepted", record)
		}
	}
	if err := os.WriteFile(b.path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.giftBudget(42, now); err == nil {
		t.Fatal("truncated ledger accepted")
	}
}

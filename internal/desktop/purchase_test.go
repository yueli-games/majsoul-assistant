package desktop

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go"
)

func TestPlannedGiftsUsesGiftPriceNotClaimThreshold(t *testing.T) {
	for _, v := range [][2]int{{0, 0}, {14999, 0}, {15000, 1}, {16000, 1}, {17999, 1}, {18000, 1}, {29999, 1}, {30000, 2}, {31000, 2}, {34000, 2}, {44000, 2}, {45000, 3}} {
		enabled, err := (giftPolicy{green: true}).estimate(v[0])
		if n := enabled.count(); err != nil || n != v[1] {
			t.Fatalf("%d → %d, want %d", v[0], n, v[1])
		}
		disabled, err := (giftPolicy{}).estimate(v[0])
		if n := disabled.count(); err != nil || n != 0 {
			t.Fatalf("disabled bought %d gifts at %d balance", n, v[0])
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
		snap, n, e := (giftPolicy{green: true}).lowerBalance(Snapshot{Balance: balance, Rank: 4}, func() ([]stock, error) {
			return []stock{{gift{ID: 4, Item: 303041, Price: greenPrice, Limit: 4}, left}}, nil
		}, func(g gift) (Snapshot, error) {
			if g.ID != 4 {
				t.Fatal(g)
			}
			requests++
			left--
			balance -= greenPrice
			return Snapshot{Balance: balance, Rank: 4}, nil
		})
		if n != tc.wantBuys || requests != tc.wantBuys || snap.Balance != tc.wantBalance || (e != nil) != tc.err {
			t.Fatalf("%+v: got %+v %d %d %v", tc, snap, n, requests, e)
		}
	}
}
func TestBuyStopsOnUnknown(t *testing.T) {
	requests := 0
	_, n, e := (giftPolicy{green: true}).lowerBalance(Snapshot{Balance: 34000, Rank: 4}, func() ([]stock, error) {
		return []stock{{gift{ID: 4, Item: 303041, Price: greenPrice, Limit: 4}, 4}}, nil
	}, func(g gift) (Snapshot, error) { requests++; return Snapshot{}, errors.New("连接中断") })
	if n != 0 || requests != 1 || e == nil || !strings.Contains(e.Error(), "连接中断") {
		t.Fatal(n, requests, e)
	}
}

func TestGiftPurchaseStopsOnStaleShelf(t *testing.T) {
	_, available, err := checkedShelf(majsoul.Shop{Goods: []majsoul.Good{{ID: 12, Bought: 1}, {ID: 4}}})
	if err != nil {
		t.Fatal(err)
	}
	s := Snapshot{Balance: 119000, Rank: 4}
	requests := 0
	_, n, err := (giftPolicy{green: true, blue: true}).lowerBalance(s, func() ([]stock, error) { return available, nil }, func(g gift) (Snapshot, error) {
		requests++
		s.Balance -= g.Price
		return s, nil
	})
	if err == nil || requests != 1 || n != 1 || s.Balance != 44000 {
		t.Fatal(requests, n, s.Balance, err)
	}
}

func TestReviveEstimateUsesSavedOptionsAndVerifiedStock(t *testing.T) {
	now := time.Now()
	s := Settings{Enabled: true, Buy: true}
	a := Snapshot{Rank: 4, Four: Level{ID: 10401}, Balance: 44000}
	v := a.view(now)
	if a.coins().EligibleWithoutBuying {
		t.Fatal("direct eligibility changed by a purchase estimate")
	}
	preview := previewRevive(false, false, a.Rank, a.Balance, s, nil)
	if preview.plan.green != 2 || preview.plan.blue != 0 || preview.plan.after != 14000 || preview.plan.after+amount != 32000 || claimLabel(v, now, s, nil) != preview.brief || claimLabel(v, now, Settings{}, nil) == preview.brief {
		t.Fatal("home did not account for green gifts", preview)
	}
	_, stock, err := checkedShelf(majsoul.Shop{Goods: []majsoul.Good{{ID: 1, Bought: 3}, {ID: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	shop := &shopInfo{Balance: a.Balance, stock: stock}
	if short := previewRevive(false, false, a.Rank, a.Balance, s, shop); short.plan.count() != 0 || short.brief == preview.brief {
		t.Fatal("insufficient stock treated as a complete plan", short)
	}
	if previewRevive(true, false, 4, a.Balance, s, nil).plan.count() != 0 || previewRevive(false, true, 4, a.Balance, s, nil).plan.count() != 0 || previewRevive(false, false, 3, a.Balance, s, nil).plan.count() != 0 {
		t.Fatal("purchase shown when claiming is blocked")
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

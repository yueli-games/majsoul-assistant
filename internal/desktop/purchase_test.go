package desktop

import (
	"errors"
	"strings"
	"testing"
)

func TestPlannedGiftsUsesGiftPriceNotClaimThreshold(t *testing.T) {
	for _, v := range [][2]int{{0, 0}, {14999, 0}, {15000, 1}, {16000, 1}, {17999, 1}, {18000, 1}, {29999, 1}, {30000, 2}, {34000, 2}, {45000, 3}} {
		if n := plannedGifts(v[0], true); n != v[1] {
			t.Fatalf("%d → %d, want %d", v[0], n, v[1])
		}
		if n := plannedGifts(v[0], false); n != 0 {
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
		snap, n, e := lowerBalance(Snapshot{Balance: balance, Rank: 4}, func() ([]stock, error) { return []stock{{gifts[0], left}}, nil }, func(g gift) (Snapshot, error) {
			if g.ID != 4 {
				t.Fatal(g)
			}
			requests++
			left--
			balance -= price
			return Snapshot{Balance: balance, Rank: 4}, nil
		})
		if n != tc.wantBuys || requests != tc.wantBuys || snap.Balance != tc.wantBalance || (e != nil) != tc.err {
			t.Fatalf("%+v: got %+v %d %d %v", tc, snap, n, requests, e)
		}
	}
}
func TestBuyStopsOnUnknown(t *testing.T) {
	requests := 0
	_, n, e := lowerBalance(Snapshot{Balance: 34000, Rank: 4}, func() ([]stock, error) { return []stock{{gifts[0], 4}}, nil }, func(g gift) (Snapshot, error) { requests++; return Snapshot{}, errors.New("连接中断") })
	if n != 0 || requests != 1 || e == nil || !strings.Contains(e.Error(), "连接中断") {
		t.Fatal(n, requests, e)
	}
}

package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Start with a real tool batch on the window's parked connection. Every
// cache hit must leave the original read timestamp and RPC counts untouched.
func TestToolCacheExpiryAndInvalidation(t *testing.T) {
	m := Manager{t.TempDir()}
	s := newPathSession(t, 12000)
	q := s.parked(m)
	plan, err := selectTools("all")
	if err != nil {
		t.Fatal(err)
	}
	report, err := q.query(t.Context(), plan, false, nil)
	if err != nil || len(report.Results) != len(plan) {
		t.Fatal("batch failed", err)
	}
	d := desk{session: readSession{profileAt: q.profileAt}, account: ui.NewSignal(m.accountView()), results: map[toolKey]*ui.Signal[*queryResult]{}}
	specs := map[toolKey]toolSpec{}
	for i, spec := range plan {
		row := report.Results[i]
		if row.Error != "" || row.Data == nil {
			t.Fatalf("unexpected tool failure: %s %s", spec.Key, row.Error)
		}
		specs[spec.Key] = spec
		d.results[spec.Key] = ui.NewSignal(&row)
		if !d.cached(spec, row.Checked) || d.cached(spec, row.Checked.Add(spec.freshFor)) || d.cached(spec, row.Checked.Add(-time.Second)) ||
			d.results[spec.Key].Peek().Checked != row.Checked {
			t.Fatal("bad cache lifetime", spec.Key)
		}
	}
	if s.profiles != 1 || s.revives != 1 || s.games != 1 || len(s.writes) != 0 {
		t.Fatal("unexpected RPC count")
	}
	// A successful read that lacks an essential field must be refreshable.
	missing := testAccount(0)
	missing.wallet.Known = false
	now := q.profileAt
	row := &queryResult{Tool: keyRevive, Checked: now, Data: missing.coins()}
	d.results[keyRevive].Set(row)
	if d.cached(specs[keyRevive], now) {
		t.Fatal("missing balance cached as authoritative")
	}
	d.results[keyRevive].Set(&queryResult{Tool: keyRevive, Checked: now, Data: testAccount(0).coins()})
	d.session.profileAt = time.Time{}
	if d.cached(specs[keyRevive], now) {
		t.Fatal("used a different profile")
	}
	d.results[keyMonth].Set(&queryResult{Tool: keyMonth, Checked: now, Data: ticketInfo{Active: true, Claimed: true, ServerTime: 161999, Expires: 250000}})
	if !d.cached(specs[keyMonth], now) || d.cached(specs[keyMonth], now.Add(time.Second)) {
		t.Fatal("server day was ignored")
	}
	d.results[keyMail].Set(&queryResult{Tool: keyMail, Checked: now, Data: mailSummary{Pending: []attachmentInfo{{Expires: uint64(now.Unix() + 1)}}}})
	if d.cached(specs[keyMail], now.Add(time.Second)) {
		t.Fatal("expired mail survived")
	}
}

func TestFullShelfMustStillMatch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		left    map[uint64]int
		refresh uint32
		ok      bool
	}{
		{"exact", map[uint64]int{4: 3, 2: 4}, 1, true},
		{"other item sold", map[uint64]int{4: 3, 2: 3}, 1, false},
		{"shelf refreshed", map[uint64]int{4: 3, 2: 4}, 2, false},
		{"other row changed", map[uint64]int{4: 3, 6: 4}, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, next := orderShelf{left: map[uint64]int{4: 4, 2: 4}}, orderShelf{left: tc.left}
			old.free.Count, next.free.Count = 1, tc.refresh
			if old.confirms(4, next) != tc.ok || old.left[4] != 4 {
				t.Fatal("invalid shelf accepted or evidence mutated")
			}
		})
	}
}

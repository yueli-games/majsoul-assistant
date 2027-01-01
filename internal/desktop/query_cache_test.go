package desktop

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yueli-games/majsoul-go"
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

func TestHomeMailDoesNotInferSuccess(t *testing.T) {
	now := time.Now()
	expires := uint64(now.Unix())
	d := desk{clock: ui.NewSignal(now), results: map[toolKey]*ui.Signal[*queryResult]{keyMail: ui.NewSignal[*queryResult](nil)}, loading: map[toolKey]*ui.Signal[bool]{keyMail: ui.NewSignal(false)}}
	success := mailSummary{Count: 1, taken: true}
	mixed := mailSummary{Count: 5, taken: true, Pending: []attachmentInfo{
		{Slots: 3, Expires: expires}, {Slots: 2, Expires: expires + 1}, {Slots: 1}, {Slots: 1, Created: expires + 20},
	}}
	for _, tc := range []struct {
		name               string
		row                *queryResult
		count              int
		claimed, uncertain bool
	}{
		{"not queried", nil, 0, false, false},
		{"empty", &queryResult{Checked: now, Data: mailSummary{}}, 0, false, false},
		{"text only", &queryResult{Checked: now, Data: mailSummary{Count: 5}}, 0, false, false},
		{"old", &queryResult{Checked: now.Add(-24 * time.Hour), Data: success}, 0, false, false},
		{"failed", &queryResult{Checked: now, Data: success, Error: "synthetic"}, 0, false, false},
		{"confirmed", &queryResult{Checked: now, Data: success}, 0, true, false},
		{"pending wins", &queryResult{Checked: now, Data: mixed}, 2, false, false},
		{"ambiguous", &queryResult{Checked: now, Data: mailSummary{Count: 2, taken: true, uncertain: true}}, 0, false, true},
	} {
		d.results[keyMail].Set(tc.row)
		got := d.giftStatus()
		if got.count != tc.count || got.claimed != tc.claimed || got.uncertain != tc.uncertain {
			t.Fatal(tc.name, got)
		}
	}
	d.results[keyMail].Set(&queryResult{Checked: now, Data: success})
	d.loading[keyMail].Set(true)
	if d.giftStatus().claimed {
		t.Fatal("stale check during refresh")
	}
}

func TestHomeMailUsesReadOnlyCacheAndClearsOnAccountChange(t *testing.T) {
	m := Manager{t.TempDir()}
	s := newPathSession(t, 45000)
	s.box = majsoul.Mailbox{Total: 2, TakenIDs: []uint32{1}, Pending: []majsoul.PendingMail{{ID: 2, Slots: 2}}}
	if err := m.cacheAccount(s.initial); err != nil {
		t.Fatal(err)
	}
	if err := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), Settings{Mode: "fixed", Start: "10:00", MailAttachments: true}); err != nil {
		t.Fatal(err)
	}
	q := s.parked(m)
	var d *desk
	x := ui.NewTester(func() { d = deskView(m, true) }, 530, 500)
	defer x.Close()
	d.session = *q
	q.idle = nil
	q.client = nil
	d.syncLogin()
	d.startRead(homeReads, true)
	for until := time.Now().Add(2 * time.Second); d.working() && time.Now().Before(until); {
		time.Sleep(time.Millisecond)
		x.Frame()
	}
	if d.working() || d.giftStatus().count != 1 || s.mailReads != 1 {
		t.Fatal("missing home mail result")
	}
	if err := x.Click("邮件礼包"); err != nil {
		t.Fatal(err)
	}
	d.unscheduleRead()
	if d.selected.Peek() != keyMail || d.page.Peek() != toolsPage {
		t.Fatal("wrong destination")
	}
	d.pending = keyMail
	d.runPendingRead()
	if d.working() || s.mailReads != 1 || len(s.grants) != 0 || len(s.writes) != 0 {
		t.Fatal("gift navigation performed extra RPC")
	}
	if err := atomic(filepath.Join(m.Dir, "desktop-login"), []byte("different synthetic login")); err != nil {
		t.Fatal(err)
	}
	d.syncLogin()
	if d.giftStatus().count != 0 || d.results[keyMail].Peek() != nil {
		t.Fatal("cross-account mail badge")
	}
}

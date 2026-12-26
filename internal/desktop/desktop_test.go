package desktop

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go"
)

func TestDailySchedule(t *testing.T) {
	s := Settings{Mode: "random", Start: "09:30", End: "11:20", Seed: "offline-fixture", Enabled: true}
	chosen, b, e := target(s, "2026-12-10")
	if e != nil || chosen < 570 || chosen > b || b != 680 {
		t.Fatal(chosen, b, e)
	}
	chosen2, _, _ := target(s, "2026-12-10")
	if chosen != chosen2 {
		t.Fatal("changed after restart")
	}
	seen := map[int]bool{}
	for d := 1; d <= 25; d++ {
		a, _, e := target(s, time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02"))
		if e != nil {
			t.Fatal(e)
		}
		seen[a] = true
	}
	if len(seen) < 8 {
		t.Fatal("daily times not varying")
	}
	x := time.Date(2026, 12, 10, chosen/60, chosen%60, 0, 0, time.UTC)
	if ok, _ := due(s, Day{}, x); !ok {
		t.Fatal("not due")
	}
	if ok, _ := due(s, Day{Date: "2026-12-10", Attempted: true}, x); ok {
		t.Fatal("duplicate")
	}
	if ok, _ := due(s, Day{}, x.Add(-time.Minute)); ok {
		t.Fatal("too early")
	}
	if ok, _ := due(s, Day{}, time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)); ok {
		t.Fatal("outside window")
	}
	s.Start = "12:00"
	s.End = "11:00"
	if _, _, e = target(s, "2026-12-10"); e == nil {
		t.Fatal("invalid window")
	}
}
func TestNativeConfig(t *testing.T) {
	if !strings.Contains(launchConfig("/A & B/Test"), "A &amp; B") {
		t.Fatal("invalid XML")
	}
	a, b := unitConfig("/A B/majsoul%")
	if !strings.Contains(a, "majsoul%%") || !strings.Contains(b, "*:*:00") {
		t.Fatal(a, b)
	}
}
func TestVerifiedStock(t *testing.T) {
	shop := majsoul.Shop{Goods: []majsoul.Good{{ID: 2}, {ID: 4, Bought: 4}, {ID: 6}}}
	_, stock, err := checkedShelf(shop)
	if err != nil || len(stock) != 2 || stock[0].Gift.ID != 2 || stock[0].Left != 4 {
		t.Fatal(stock, err)
	}
	for _, invalid := range []majsoul.Good{{ID: 2}, {ID: 8, Bought: 5}, {ID: 99999}} {
		if _, _, err := checkedShelf(majsoul.Shop{Goods: append(shop.Goods, invalid)}); err == nil {
			t.Fatal("accepted invalid stock", invalid)
		}
	}
}

func TestLoginRecord(t *testing.T) {
	const email = "mock@example.invalid"
	cred, err := majsoul.NewCredentials(email, []byte("not-a-real-password"))
	if err != nil {
		t.Fatal(err)
	}
	record := cred.ExportLoginRecord()
	defer clear(record)
	user, digest, ok := bytes.Cut(record, []byte{'\n'})
	if !ok || string(user) != email || len(digest) != 64 {
		t.Fatal("unexpected login record format")
	}
	restored, err := majsoul.ParseLoginRecord(record)
	if err != nil || restored != cred {
		t.Fatal("saved login could not be restored")
	}
	if _, err := majsoul.ParseLoginRecord(record[:len(record)-1]); err == nil {
		t.Fatal("invalid login accepted")
	}
}

func TestRescheduleReplacesTimeWithoutReattempt(t *testing.T) {
	day := "2026-12-10"
	now := time.Date(2026, 12, 10, 10, 15, 0, 0, time.UTC)
	old := Settings{Mode: "fixed", Start: "11:00", Enabled: true, Seed: "stable"}
	edited, err := replaceSettings(old, Settings{Mode: "fixed", Start: "12:00"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !edited.Enabled || edited.Seed != old.Seed {
		t.Fatal("system schedule state was replaced")
	}
	if ok, _ := due(edited, Day{}, time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)); ok {
		t.Fatal("old time stayed active")
	}
	newTime := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	if ok, _ := due(edited, Day{}, newTime); !ok {
		t.Fatal("new time was not active")
	}
	if ok, _ := due(edited, Day{Date: day, Attempted: true}, newTime); ok {
		t.Fatal("edited time caused duplicate")
	}
	missed, err := replaceSettings(old, Settings{Mode: "fixed", Start: "10:12"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := due(missed, Day{}, now); ok {
		t.Fatal("saving a past time ran immediately")
	}
	if next, _, err := target(missed, "2026-12-11"); err != nil || next != 612 {
		t.Fatal(next, err)
	}
}
func TestRandomStopsAtWindowAndPreservesChoiceOnPolicyEdit(t *testing.T) {
	now := time.Date(2026, 12, 10, 10, 15, 0, 0, time.UTC)
	date := now.Format("2006-01-02")
	old := Settings{Mode: "random", Start: "10:00", End: "12:00", Enabled: true, Seed: "stable"}
	changed, err := replaceSettings(old, Settings{Mode: "random", Start: "09:00", End: "11:00"}, now)
	if err != nil {
		t.Fatal(err)
	}
	n, _, err := target(changed, date)
	if err != nil || n < 616 || n > 660 {
		t.Fatal(n, err)
	}
	buy := changed
	buy.AutoBuyGifts = true
	updated, err := replaceSettings(changed, buy, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	m, _, err := target(updated, date)
	if err != nil || m != n {
		t.Fatal("changing buy option rerolled time", m, n, err)
	}
}

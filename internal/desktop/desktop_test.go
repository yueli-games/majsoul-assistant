package desktop

import (
	"strings"
	"testing"
	"time"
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
func TestProtoAndStock(t *testing.T) {
	f, e := decode(joinBytes(vv(1, 4), vv(1, 6), bb(2, []byte{1, 2})))
	if e != nil || len(f[1]) != 2 || f.num(1) != 4 {
		t.Fatal(f, e)
	}
	if _, e = decode([]byte{0x0a, 0x80}); e == nil {
		t.Fatal("parsed corrupt protobuf")
	}
	shop, _ := decode(bb(2, bb(1, joinBytes(bb(1, []byte{2, 4, 6}), bb(2, joinBytes(vv(1, 4), vv(2, 4)))))))
	g, e := chooseGift(shop)
	if e != nil || g.ID != 2 {
		t.Fatal(g, e)
	}
	p, e := loginPacket(hashLogin("mock@example.invalid", "not-a-real-password"))
	if e != nil {
		t.Fatal(e)
	}
	fields, e := decode(p)
	if e != nil || len(fields.buf(2)) != 64 || len(fields[7]) != 0 {
		t.Fatal("unexpected login fields")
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
	buy.Buy = true
	updated, err := replaceSettings(changed, buy, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	m, _, err := target(updated, date)
	if err != nil || m != n {
		t.Fatal("changing buy option rerolled time", m, n, err)
	}
}

package desktop

import (
	"testing"
	"time"
)

func clockAt(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, time.UTC) }
func TestCatchUpAfterColdBoot(t *testing.T) {
	s := Settings{Mode: "fixed", Start: "02:00", Enabled: true, CatchUp: true}
	for _, k := range []struct {
		now  time.Time
		day  Day
		want bool
	}{
		{clockAt(10, 1, 59), Day{}, false},
		{clockAt(10, 2, 0), Day{}, true},
		{clockAt(10, 3, 0), Day{}, true},
		{clockAt(10, 8, 0), Day{}, true},
		{clockAt(10, 8, 1), Day{}, true},
		{clockAt(10, 23, 59), Day{}, true},
		{clockAt(11, 0, 0), Day{}, false},
		{clockAt(10, 3, 0), Day{Date: "2026-12-10", Attempted: true}, false},
		{clockAt(11, 0, 30), Day{Date: "2026-12-10"}, false},
	} {
		ok, e := due(s, k.day, k.now)
		if e != nil || ok != k.want {
			t.Fatalf("%+v got %v %v", k, ok, e)
		}
	}
	s.CatchUp = false
	if ok, _ := due(s, Day{}, clockAt(10, 3, 0)); ok {
		t.Fatal("catchup disabled")
	}
}
func TestCatchUpRescheduleAndMidnight(t *testing.T) {
	old := Settings{Mode: "fixed", Start: "02:00", Enabled: true, CatchUp: true, Seed: "fixture"}
	late, e := replaceSettings(old, Settings{Mode: "fixed", Start: "02:10", CatchUp: true}, clockAt(10, 3, 0))
	if e != nil {
		t.Fatal(e)
	}
	if ok, _ := due(late, Day{}, clockAt(10, 3, 1)); ok {
		t.Fatal("changed to past time and immediately ran")
	}
	if ok, _ := due(late, Day{}, clockAt(11, 2, 10)); !ok {
		t.Fatal("next day was lost")
	}
	late.Start = "23:50"
	late.ChangedDate = ""
	if ok, _ := due(late, Day{}, clockAt(11, 0, 10)); ok {
		t.Fatal("spilled across midnight")
	}
}
func TestBootConnectivityBackoffAndOneLogin(t *testing.T) {
	s := Settings{Mode: "fixed", Start: "02:00", Enabled: true, CatchUp: true}
	now := clockAt(10, 3, 0)
	d := reserveProbe(Day{}, now)
	if d.Attempted || d.Probes != 1 {
		t.Fatalf("%+v", d)
	}
	if ok, _ := due(s, d, now.Add(time.Minute)); ok {
		t.Fatal("retry before backoff")
	}
	if ok, _ := due(s, d, now.Add(3*time.Minute)); !ok {
		t.Fatal("startup connectivity retry lost")
	}
	d = reserveProbe(d, now.Add(3*time.Minute))
	d.Attempted = true
	if ok, _ := due(s, d, now.Add(time.Hour)); ok {
		t.Fatal("repeated auth after an attempt")
	}
	d.Attempted = false
	d = reserveProbe(d, now.Add(13*time.Minute))
	d = reserveProbe(d, now.Add(43*time.Minute))
	if ok, _ := due(s, d, now.Add(2*time.Hour)); ok {
		t.Fatal("gateway retry budget ignored")
	}
}

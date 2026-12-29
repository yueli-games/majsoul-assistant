package desktop

import (
	"time"

	"github.com/yueli-games/majsoul-go"
)

// Cache hits never advance Checked. Use wall time so a sleeping laptop
// cannot extend a result's life.
func freshAt(checked, now time.Time, lifetime time.Duration) bool {
	age := now.Round(0).Sub(checked)
	return age >= 0 && age < lifetime
}

func currentReviveDay(checked, now time.Time) bool {
	return !checked.IsZero() && majsoul.SameGameDay(checked, now) &&
		checked.Local().Format("2006-01-02") == now.Local().Format("2006-01-02")
}

func (t ticketInfo) current(checked, now time.Time) bool {
	if checked.IsZero() {
		return false
	}
	elapsed := now.Round(0).Sub(checked.Round(0))
	if elapsed < 0 || (elapsed-now.Sub(checked)).Abs() > time.Second {
		return false
	}
	if t.ServerTime == 0 {
		return !t.Active && !t.Claimed && t.Expires == 0
	}
	server := time.Unix(int64(t.ServerTime), 0)
	current := server.Add(elapsed)
	return majsoul.SameGameDay(server, current) && (!t.Active || uint64(current.Unix()) < t.Expires)
}

// Called on the window thread when dispatching an automatic read, including
// after a queued selection has waited for a different worker to finish.
func (d *desk) cached(spec toolSpec, now time.Time) bool {
	r := d.results[spec.Key].Peek()
	if r == nil || r.Error != "" || r.Data == nil || !freshAt(r.Checked, now, spec.freshFor) {
		return false
	}
	if needsBalance(spec.Key) && !d.session.freshProfile(d.account.Peek(), now) {
		return false
	}
	switch data := r.Data.(type) {
	case coinInfo:
		return data.BalanceKnown && data.GameKnown && !data.Four.Stale && !data.Three.Stale && currentReviveDay(r.Checked, now)
	case ticketInfo:
		return data.current(r.Checked, now)
	case shopInfo:
		return data.BalanceKnown && majsoul.SameGameDay(r.Checked, now)
	case taskInfo, characterInfo:
		return majsoul.SameGameDay(r.Checked, now)
	case mailSummary:
		for _, item := range data.Pending {
			if item.Expires > uint64(r.Checked.Unix()) && item.Expires <= uint64(now.Unix()) {
				return false
			}
		}
	}
	return true
}

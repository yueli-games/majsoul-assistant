package desktop

import "time"

// Cache hits never advance Checked. Use wall time so a sleeping laptop
// cannot extend a result's life.
func freshAt(checked, now time.Time, lifetime time.Duration) bool {
	age := now.Round(0).Sub(checked)
	return age >= 0 && age < lifetime
}

func sameRewardDay(checked, now time.Time) bool {
	return rewardDay(uint64(checked.Unix())) == rewardDay(uint64(now.Unix()))
}

func currentReviveDay(checked, now time.Time) bool {
	return !checked.IsZero() && sameRewardDay(checked, now) &&
		checked.Local().Format("2006-01-02") == now.Local().Format("2006-01-02")
}

func (t ticketInfo) current(checked, now time.Time) bool {
	return sameRewardDay(checked, now) && (!t.Active || uint64(now.Unix()) < t.Expires)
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
		return currentReviveDay(r.Checked, now)
	case ticketInfo:
		return data.current(r.Checked, now)
	case taskInfo, shopInfo, characterInfo:
		return sameRewardDay(r.Checked, now)
	case mailSummary:
		for _, item := range data.Pending {
			if item.Expires > uint64(r.Checked.Unix()) && item.Expires <= uint64(now.Unix()) {
				return false
			}
		}
	}
	return true
}

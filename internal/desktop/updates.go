package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/yueli-games/majsoul-assistant/internal/appupdate"
)

const updateInterval = 24 * time.Hour

// These preferences are independent of the game account, the schedule
// and the day's reward ledger. Only the interactive window uses them.
type updatePreferences struct {
	Channel    appupdate.Channel `json:"channel"`
	ManualOnly bool              `json:"manual_only"`
	LastCheck  time.Time         `json:"last_check,omitempty"`
	Skipped    string            `json:"skipped,omitempty"`
}

var (
	errUpdateSettings = errors.New("无法读写更新设置，请检查本机存储权限")
	errUpdateChanged  = errors.New("更新渠道已在另一窗口切换，请重新检查")
	errUpdateReplaced = errors.New("程序已被其他窗口更新，请退出后重新打开")
)

func (m Manager) updateSettings() (updatePreferences, error) {
	p, err := readJSON(filepath.Join(m.Dir, "desktop-updates.json"), updatePreferences{Channel: appupdate.GitHub})
	if err != nil || !p.Channel.Valid() {
		return updatePreferences{}, errUpdateSettings
	}
	return p, nil
}

func (m Manager) editUpdates(edit func(*updatePreferences) bool) (updatePreferences, error) {
	unlock, err := m.lock("update-settings", "更新设置")
	if err != nil {
		return updatePreferences{}, err
	}
	defer unlock()
	p, err := m.updateSettings()
	if err != nil {
		return p, err
	}
	if edit(&p) {
		if !p.Channel.Valid() || jsonSave(filepath.Join(m.Dir, "desktop-updates.json"), p) != nil {
			return updatePreferences{}, errUpdateSettings
		}
	}
	return p, nil
}

// Reserve a check before its first request, so two windows opening together
// cannot both poll. Manual checks bypass the interval and a skipped version.
func (m Manager) beginUpdateCheck(automatic bool, now time.Time) (updatePreferences, bool, error) {
	var check bool
	p, err := m.editUpdates(func(p *updatePreferences) bool {
		if automatic && (p.ManualOnly || !p.LastCheck.IsZero() && !now.Before(p.LastCheck) && now.Sub(p.LastCheck) < updateInterval) {
			return false
		}
		check = true
		p.LastCheck = now
		return true
	})
	return p, check && err == nil, err
}

type updateTarget struct {
	path    string
	initial os.FileInfo
}

func runningApplication() updateTarget {
	path, err := os.Executable()
	if err != nil {
		return updateTarget{}
	}
	file, _ := os.Stat(path)
	return updateTarget{path, file}
}

func (t updateTarget) current() bool {
	st, err := os.Stat(t.path)
	return err == nil && t.initial != nil && os.SameFile(st, t.initial) && st.Size() == t.initial.Size() && st.ModTime().Equal(t.initial.ModTime())
}

// Wait outside the account lock while the scheduler finishes. Hold it only
// for MyGo's local recheck, extraction and replacement. A staged Mac bundle
// is swapped by MyGo when the process exits, so retain the lock until quit.
func (m Manager) enterUpdate(ctx context.Context, target updateTarget, channel appupdate.Channel, waiting func()) (func(), error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		unlock, err := m.acquire()
		if err == nil {
			p, e := m.updateSettings()
			switch {
			case e != nil:
				err = e
			case p.Channel != channel:
				err = errUpdateChanged
			case !target.current():
				err = errUpdateReplaced
			default:
				return unlock, nil
			}
			unlock()
			return nil, err
		}
		if !errors.Is(err, errLockBusy) {
			return nil, err
		}
		if waiting != nil {
			waiting()
			waiting = nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

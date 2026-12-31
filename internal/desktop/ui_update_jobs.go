package desktop

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yueli-games/majsoul-assistant/internal/appupdate"
	"github.com/yueli-games/majsoul-assistant/internal/updatefeed"
)

type updatePhase int

const (
	updateIdle updatePhase = iota
	updateChecking
	updateCurrent
	updateAvailable
	updateDownloading
	updateWaiting
	updateInstalling
)

type updateView struct {
	open       *ui.Signal[bool]
	phase      *ui.Signal[updatePhase]
	prefs      *ui.Signal[updatePreferences]
	message    *ui.Signal[string]
	downloaded *ui.Signal[int64]
	offer      *ui.Signal[*appupdate.Offer]
	target     updateTarget
	check      func(context.Context, appupdate.Channel) (*appupdate.Offer, error)
	timer      func()
	cancel     context.CancelFunc
	done       chan struct{}
	release    func()
	autoDialog bool
}

func newUpdateView(m Manager) *updateView {
	p, err := m.updateSettings()
	u := &updateView{open: ui.NewSignal(false), phase: ui.NewSignal(updateIdle), prefs: ui.NewSignal(p),
		message: ui.NewSignal(""), downloaded: ui.NewSignal[int64](0), offer: ui.NewSignal[*appupdate.Offer](nil),
		target: runningApplication(), check: appupdate.Check}
	if err != nil {
		u.message.Set(err.Error())
	}
	return u
}

func (u *updateView) close() {
	if u.timer != nil {
		u.timer()
	}
	if u.cancel != nil {
		u.cancel()
	}
	if u.done != nil {
		<-u.done
	}
	if u.release != nil {
		u.release()
	}
}

func (d *desk) hasUpdate() bool { return d.updates.offer.Get() != nil }

// Schedule only inside a real GUI window. Closing the window cancels the
// timer and any HTTP work; --tick, --tools and --window-smoke never check.
func (d *desk) scheduleUpdateCheck() {
	if !appupdate.Configured() {
		return
	}
	u := d.updates
	var tick func()
	tick = func() {
		if d.lifetime.Err() != nil {
			return
		}
		if !u.open.Peek() && u.phase.Peek() != updateChecking && u.phase.Peek() < updateDownloading {
			d.checkForUpdate(true)
		}
		next := updateInterval
		if p := u.prefs.Peek(); !p.ManualOnly {
			next = min(updateInterval, max(time.Minute, time.Until(p.LastCheck.Add(updateInterval))))
		}
		u.timer = d.ctx.After(next, tick)
	}
	u.timer = d.ctx.After(10*time.Second, tick)
}

func (u *updateView) sync(p updatePreferences) {
	if p.Channel != u.prefs.Peek().Channel {
		u.phase.Set(updateIdle)
		u.offer.Set(nil)
		u.message.Set("")
	}
	u.prefs.Set(p)
}

func (d *desk) updateOption(edit func(*updatePreferences) bool) bool {
	u := d.updates
	if u.phase.Peek() == updateChecking || u.phase.Peek() >= updateDownloading {
		return false
	}
	p, err := d.m.editUpdates(edit)
	if err != nil {
		u.message.Set(err.Error())
		return false
	}
	u.sync(p)
	return true
}

func (d *desk) selectChannel(c appupdate.Channel) {
	d.updateOption(func(p *updatePreferences) bool {
		if p.Channel == c {
			return false
		}
		p.Channel = c
		p.LastCheck = time.Time{}
		return true
	})
}

func (d *desk) skipUpdate() {
	u := d.updates
	if offer := u.offer.Peek(); offer != nil && d.updateOption(func(p *updatePreferences) bool {
		p.Skipped = offer.Version
		return true
	}) {
		u.offer.Set(nil)
		u.phase.Set(updateIdle)
		u.open.Set(false)
	}
}

// Only known, public error classes go into the UI. Transport errors may
// contain signed URLs or system proxy credentials.
func updateProblem(err error) string {
	for _, known := range []error{updatefeed.ErrInvalid, appupdate.ErrUnavailable, appupdate.ErrNotPublished,
		appupdate.ErrNetwork, appupdate.ErrArchive, appupdate.ErrInstall, errUpdateSettings,
		errUpdateChanged, errUpdateReplaced, errLockStore, errLockBusy} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "等待超时，请稍后重试"
	}
	return "更新未完成，请稍后重试或切换渠道"
}

func (d *desk) checkForUpdate(automatic bool) {
	u := d.updates
	if u.phase.Peek() == updateChecking || u.phase.Peek() >= updateDownloading {
		return
	}
	prefs, check, err := d.m.beginUpdateCheck(automatic, time.Now())
	if err != nil {
		u.message.Set(updateProblem(err))
		return
	}
	u.sync(prefs)
	if !check {
		return
	}
	ctx, cancel := context.WithCancel(d.lifetime)
	done := make(chan struct{})
	u.cancel, u.done = cancel, done
	u.phase.Set(updateChecking)
	u.message.Set("")
	u.offer.Set(nil)
	u.autoDialog = automatic && !u.open.Peek()
	go func() {
		offer, err := u.check(ctx, prefs.Channel)
		cancel()
		close(done)
		if d.lifetime.Err() != nil {
			return
		}
		d.ctx.Post(func() {
			if d.lifetime.Err() != nil {
				return
			}
			u.done, u.cancel = nil, nil
			u.phase.Set(updateIdle)
			p, e := d.m.updateSettings()
			if e != nil {
				u.message.Set(updateProblem(e))
				return
			}
			u.sync(p)
			if p.Channel != prefs.Channel {
				u.message.Set(errUpdateChanged.Error())
				return
			}
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				u.message.Set(updateProblem(err))
				return
			}
			if offer == nil {
				u.phase.Set(updateCurrent)
				return
			}
			if automatic && (p.ManualOnly || p.Skipped == offer.Version) {
				return
			}
			u.offer.Set(offer)
			u.phase.Set(updateAvailable)
			// Don't interrupt entry of login details, an edit, or a game task.
			if u.autoDialog && !d.network.open.Peek() && !d.working() && !d.form.dirty() && !d.editing.Peek() && !d.gallery.syncing.Peek() {
				u.open.Set(true)
			}
		})
	}()
}

func (d *desk) installBlock() string {
	switch {
	case d.form.dirty():
		return "请先保存修改的设置，再安装更新。"
	case d.working() || d.gallery.syncing.Get():
		return "请等当前操作完成，再安装更新。"
	default:
		return ""
	}
}

func (d *desk) installUpdate() {
	u := d.updates
	o := u.offer.Peek()
	if o == nil || u.phase.Peek() != updateAvailable || d.installBlock() != "" {
		return
	}
	cfg, err := d.m.updateSettings()
	if err != nil {
		u.message.Set(updateProblem(err))
		return
	}
	if o.Channel != cfg.Channel {
		u.sync(cfg)
		u.message.Set(errUpdateChanged.Error())
		return
	}
	if !u.target.current() {
		u.message.Set(errUpdateReplaced.Error())
		return
	}
	d.unscheduleRead()
	d.busy.Set("正在更新助手")
	u.message.Set("")
	u.downloaded.Set(0)
	u.phase.Set(updateDownloading)
	ctx, cancel := context.WithTimeout(d.lifetime, 10*time.Minute)
	done := make(chan struct{})
	u.done, u.cancel = done, cancel
	post := func(f func()) {
		if d.lifetime.Err() != nil {
			return
		}
		d.ctx.Post(func() {
			if d.lifetime.Err() == nil && u.done == done {
				f()
			}
		})
	}
	go func() {
		defer cancel()
		err := o.Install(ctx, func(n, total int64) {
			post(func() { u.downloaded.Set(n) })
		}, func() error {
			release, e := d.m.enterUpdate(ctx, u.target, o.Channel, func() { post(func() { u.phase.Set(updateWaiting) }) })
			if e != nil {
				return e
			}
			u.release = release
			post(func() { u.phase.Set(updateInstalling) })
			return nil
		})
		if err != nil && u.release != nil {
			u.release()
			u.release = nil
		}
		close(done)
		post(func() {
			u.done, u.cancel = nil, nil
			if err == nil {
				// The user chose "更新并重启". Do not run additional game
				// work between the local commit and the real app shutdown.
				mygo.App.Relaunch()
				return
			}
			d.busy.Set("")
			u.phase.Set(updateAvailable)
			if !errors.Is(err, context.Canceled) {
				u.message.Set(updateProblem(err))
			}
		})
	}()
}

package desktop

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func desktop(m Manager, smoke bool) {
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{Title: "雀魂助手", Width: 1120, Height: 700, MinWidth: 530, MinHeight: 500,
			Content: ui.View(func() { deskView(m, smoke) })})
		if runtime.GOOS == "darwin" {
			if err := mygo.App.Dock.SetIcon(windowMark()); err != nil {
				log.Printf("Dock icon: %v", err)
			}
		} else if err := win.SetIcon(windowMark()); err != nil {
			log.Printf("window icon: %v", err)
		}
		if smoke {
			go func() {
				time.Sleep(1400 * time.Millisecond)
				win.Update(func() { fmt.Println("MyGo native window smoke passed"); mygo.App.Quit() })
			}()
		}
	})
	if e := mygo.App.Run(); e != nil {
		log.Fatal(e)
	}
}

type page int

type queryProgress struct{ done, total int }

const (
	homePage page = iota
	toolsPage
	settingsPage
	helpPage
	historyPage
	galleryPage
)

// Window-scoped signals survive navigation. A resize or a local
// selection sends no requests.
type desk struct {
	m                  Manager
	updates            *updateView
	network            *networkView
	gallery            *galleryView
	session            readSession
	ctx                *ui.Context
	lifetime           context.Context
	jobDone            <-chan struct{}
	page, back         *ui.Signal[page]
	connected, editing *ui.Signal[bool]
	email, password    *ui.Signal[string]
	account            *ui.Signal[AccountView]
	refreshError       *ui.Signal[string]
	busy, notice       *ui.Signal[string]
	nextRun            *ui.Signal[string]
	latest             *ui.Signal[Entry]
	clock              *ui.Signal[time.Time]
	settings           *ui.Signal[Settings]
	form               scheduleForm

	selected        *ui.Signal[toolKey]
	group           *ui.Signal[int]
	pending         toolKey
	pendingWallet   bool
	stopPending     func()
	results         map[toolKey]*ui.Signal[*queryResult]
	loading         map[toolKey]*ui.Signal[bool]
	progress        *ui.Signal[queryProgress]
	queryCancel     context.CancelFunc
	hideNotice      func()
	accountID       uint64
	loginFile       os.FileInfo
	characterID     *ui.Signal[uint64]
	characterSearch *ui.Signal[string]
	previewSkin     *ui.Signal[uint64]
	allCharacters   *ui.Signal[bool]
}

func deskView(m Manager, smoke bool) *desk {
	initial, err := m.settings()
	cached := m.accountView()
	have := !cached.Updated.IsZero()
	if !smoke {
		_, e := m.gameCredentials()
		have = e == nil
	}
	lifetime, cancel := context.WithCancel(context.Background())
	d := &desk{
		gallery: newGallery(),
		updates: newUpdateView(m), network: newNetworkView(),
		m: m, session: readSession{m: m}, ctx: ui.Current(), lifetime: lifetime, page: ui.NewSignal(homePage), back: ui.NewSignal(homePage),
		account: ui.NewSignal(cached), refreshError: ui.NewSignal(""), connected: ui.NewSignal(have), editing: ui.NewSignal(!have),
		email: ui.NewSignal(""), password: ui.NewSignal(""),
		busy: ui.NewSignal(""), notice: ui.NewSignal(""), nextRun: ui.NewSignal(m.planText()),
		latest: ui.NewSignal(lastRun(m)), clock: ui.NewSignal(time.Now()),
		settings: ui.NewSignal(initial), form: newScheduleForm(initial),
		selected: ui.NewSignal(keyRecords), group: ui.NewSignal(0), results: make(map[toolKey]*ui.Signal[*queryResult]),
		loading:  make(map[toolKey]*ui.Signal[bool]),
		progress: ui.NewSignal(queryProgress{}), characterID: ui.NewSignal[uint64](0), characterSearch: ui.NewSignal(""),
		previewSkin: ui.NewSignal[uint64](0), allCharacters: ui.NewSignal(false),
	}
	for _, spec := range toolCatalog {
		d.results[spec.Key] = ui.NewSignal[*queryResult](nil)
		d.loading[spec.Key] = ui.NewSignal(false)
	}
	if err != nil {
		d.notice.Set("设置读取失败：" + err.Error())
	}
	d.ctx.SetTheme(ui.DarkTheme().WithAccent(gold))
	if !smoke {
		d.syncLogin()
		d.watchLocalState()
		d.scheduleUpdateCheck()
		if have {
			// Delay only long enough to coalesce a navigation click at startup.
			d.stopPending = d.ctx.After(220*time.Millisecond, func() {
				d.stopPending = nil
				if d.page.Peek() == homePage && !d.editing.Peek() && !d.working() {
					d.startRead("revive,month", true)
				}
			})
		}
	}
	// Do not let a normal window close strand the account/schedule lock.
	// Workers signal completion before posting, never waiting for the UI.
	ui.OnCleanup(func() {
		cancel()
		d.updates.close()
		d.network.close()
		d.gallery.close()
		d.unscheduleRead()
		if d.hideNotice != nil {
			d.hideNotice()
		}
		if d.jobDone != nil {
			<-d.jobDone
		}
		d.session.close()
	})
	d.render()
	return d
}

func (d *desk) render() {
	size := d.ctx.Size()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(ink), s.TextColor(cream)).Children(func() {
		d.updateDialog()
		d.networkDialog()
		ui.Shortcut(0, ui.KeyEscape, d.escape)
		ui.DynamicOn(d.page.Get, func(p page) {
			if p == homePage {
				ui.Image(spring()).Fit(ui.Cover).ObjectPosition(.27, .27).Style(backdrop()).IgnoreInput(true)
			} else {
				ui.Image(night()).Fit(ui.Cover).ObjectPosition(.5, .15).Style(backdrop()).IgnoreInput(true)
			}
			ui.DynamicOn(func() layout { return windowLayout(size.Get()) }, func(l layout) {
				if p == homePage {
					d.home(l)
				} else {
					d.nightPage(l, p)
				}
			})
		})
		ui.Show(func() bool { return d.notice.Get() != "" }, func() {
			ui.Show(func() bool { return d.page.Get() == homePage && !d.editing.Get() }, func() {
				ui.DynamicOn(func() layout { return windowLayout(size.Get()) }, d.homeNotice)
			}, func() {
				ui.Row().Style(s.Position(s.Absolute), s.Left(12), s.Right(12), s.Bottom(10), s.Padding(10, 16), s.Gap(10), s.Align(s.Center)).
					Draw(frame(plum)).Children(func() {
					ui.Text(d.notice).Style(flex(), s.FontSize(14), s.MaxLines(3)).Selectable().Tooltip(d.notice)
					button("关闭提示", dark, 32, 13, d.dismissNotice)
				})
			})
		})
	})
}

// Check the scheduler's atomic account file independently of the slower
// settings refresh. This timer never logs in or polls the game.
func (d *desk) watchLocalState() {
	closed := make(chan struct{})
	ui.OnCleanup(func() { close(closed) })
	path := filepath.Join(d.m.Dir, "desktop-account-view.json")
	seen, _ := os.Stat(path)
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		var next time.Time
		for {
			select {
			case <-closed:
				return
			case now := <-ticker.C:
				file, err := os.Stat(path)
				changed := err == nil && (seen == nil || !os.SameFile(file, seen) || file.ModTime() != seen.ModTime())
				seen = file
				refresh := changed || !now.Before(next)
				if refresh {
					next = now.Add(15 * time.Second)
				}
				d.ctx.Post(func() {
					if d.lifetime.Err() != nil || d.working() {
						return
					}
					if refresh {
						d.syncLocal()
					}
					if d.session.balanceChanged() {
						d.readWallet(notificationRead)
					}
				})
			}
		}
	}()
}

func (d *desk) syncLocal() {
	d.syncLogin()
	d.nextRun.Set(d.m.planText())
	latest := lastRun(d.m)
	if latest != d.latest.Peek() {
		// A reward run may have changed the ticket, inventory and balance.
		for _, key := range []toolKey{keyMonth, keyRevive, keyBag, keyShop} {
			d.results[key].Set(nil)
		}
	}
	d.latest.Set(latest)
	d.clock.Set(time.Now())
	d.syncAccount()
	if v, err := d.m.settings(); err == nil {
		d.settings.Set(v)
		d.form.sync(v)
	}
}

// Cache hits bypass readSession.open, so check for a credential replacement
// before displaying another page, even if the socket is currently idle.
func (d *desk) syncLogin() {
	info, _ := os.Stat(filepath.Join(d.m.Dir, "desktop-login"))
	if d.loginFile != nil && !sameLogin(info, d.loginFile) {
		d.clearQueries()
		d.refreshError.Set("")
		d.syncAccount()
	}
	d.loginFile = info
}

func (d *desk) syncAccount() {
	next := d.m.accountView()
	prev := d.account.Peek()
	if next.Updated != prev.Updated {
		d.refreshError.Set("")
	}
	walletChanged := next.Balance != prev.Balance || next.BalanceKnown != prev.BalanceKnown
	if walletChanged {
		d.results[keyShop].Set(nil)
		d.results[keyBag].Set(nil)
	}
	if walletChanged || next.Claimed != prev.Claimed || next.Playing != prev.Playing || next.GameKnown != prev.GameKnown || next.Four != prev.Four || next.Three != prev.Three {
		d.results[keyRevive].Set(nil)
	}
	d.account.Set(next)
}

func scheduledEntries(m Manager) ([]Entry, error) {
	entries, err := m.history()
	var out []Entry
	for _, entry := range entries {
		// Manual balance queries from older builds do not belong here.
		if !strings.HasPrefix(entry.Text, "余额 ") {
			out = append(out, entry)
		}
	}
	return out, err
}

func lastRun(m Manager) Entry {
	entries, err := scheduledEntries(m)
	if err != nil {
		return Entry{Text: errHistoryRead.Error()}
	}
	if len(entries) > 0 {
		return entries[0]
	}
	return Entry{}
}

func (d *desk) working() bool { return d.busy.Get() != "" }

func (d *desk) refreshingAll() bool {
	return d.busy.Get() == "查询中" && d.progress.Get().total == len(toolCatalog)
}

func (d *desk) dismissNotice() {
	if d.hideNotice != nil {
		d.hideNotice()
		d.hideNotice = nil
	}
	d.notice.Set("")
}

func (d *desk) briefNotice(message string) {
	d.dismissNotice()
	d.notice.Set(message)
	d.hideNotice = d.ctx.After(7*time.Second, func() { d.hideNotice = nil; d.notice.Set("") })
}

func (d *desk) returnToParent() {
	if d.page.Peek() == historyPage {
		d.open(settingsPage)
		return
	}
	d.open(d.back.Peek())
}

func (d *desk) escape() {
	switch {
	case d.notice.Peek() != "":
		d.dismissNotice()
	case d.queryCancel != nil:
		d.cancelQuery()
	case d.page.Peek() == historyPage || d.page.Peek() == settingsPage || d.page.Peek() == helpPage:
		d.returnToParent()
	case d.page.Peek() == galleryPage:
		d.openTool("")
	case d.page.Peek() == toolsPage && d.selected.Peek() == keyCharacters && d.previewSkin.Peek() != 0:
		d.previewSkin.Set(0)
	case d.page.Peek() == toolsPage && d.selected.Peek() != "":
		d.openTool("")
	case d.page.Peek() != homePage:
		d.open(homePage)
	case d.connected.Peek() && d.editing.Peek() && !d.working():
		d.cancelAccountChange()
	}
}

func (d *desk) open(p page) {
	if (p == homePage || p == toolsPage) && d.connected.Peek() {
		d.syncLogin()
	}
	backFromTool := p == homePage && d.page.Peek() == toolsPage && d.selected.Peek() != ""
	if p != toolsPage {
		d.unscheduleRead()
	}
	if p != homePage && d.page.Peek() == homePage {
		d.password.Set("")
	}
	if p == settingsPage || p == helpPage {
		switch cur := d.page.Peek(); cur {
		case homePage, toolsPage, galleryPage:
			d.back.Set(cur)
		}
	}
	d.page.Set(p)
	if backFromTool && d.connected.Peek() && !d.editing.Peek() && !d.refreshingAll() && !d.loading[keyRevive].Peek() && !d.loading[keyShop].Peek() {
		d.stopPending = d.ctx.After(220*time.Millisecond, func() {
			d.stopPending = nil
			d.pendingWallet = true
			d.runPendingRead()
		})
	}
}

func (d *desk) openTool(key toolKey) {
	d.unscheduleRead()
	if key != "" {
		d.group.Set(groupIndex(key))
	}
	d.selected.Set(key)
	d.open(toolsPage)
	// A full refresh already covers the selection, even if its result has
	// arrived while other tools are still running.
	if key == "" || !d.connected.Peek() || d.loading[key].Peek() || d.refreshingAll() {
		return
	}
	// Let a quick series of navigation clicks settle before sending a request.
	d.stopPending = d.ctx.After(220*time.Millisecond, func() {
		d.stopPending = nil
		d.pending = key
		d.runPendingRead()
	})
}

func (d *desk) unscheduleRead() {
	if d.stopPending != nil {
		d.stopPending()
		d.stopPending = nil
	}
	d.pending = ""
	d.pendingWallet = false
}

func (d *desk) runPendingRead() {
	if d.pendingWallet && !d.working() {
		d.pendingWallet = false
		if d.lifetime.Err() == nil && d.page.Peek() == homePage && !d.editing.Peek() {
			d.readWallet(automaticRead)
		}
		return
	}
	key := d.pending
	if key == "" || d.working() {
		return
	}
	d.pending = ""
	if d.lifetime.Err() != nil || d.page.Peek() != toolsPage || d.selected.Peek() != key || !d.connected.Peek() {
		return
	}
	d.startRead(string(key), true)
}

// Job arguments are captured on the UI thread. The return function runs
// there too, after the worker releases the manager lock.
func (d *desk) work(label string, job func() (func(), error)) {
	if d.working() {
		return
	}
	d.busy.Set(label)
	d.dismissNotice()
	done := make(chan struct{})
	d.jobDone = done
	go func() {
		apply, err := job()
		close(done)
		if d.lifetime.Err() != nil {
			return
		}
		d.ctx.Post(func() {
			d.jobDone = nil
			d.syncLocal()
			d.busy.Set("")
			if err != nil {
				d.notice.Set(err.Error())
			}
			if apply != nil {
				apply()
			}
			d.runPendingRead()
		})
	}()
}

func (d *desk) cancelQuery() {
	d.unscheduleRead()
	if d.queryCancel != nil {
		d.queryCancel()
	}
}

func (d *desk) clearQueries() {
	d.accountID = 0
	d.characterID.Set(0)
	d.characterSearch.Set("")
	d.previewSkin.Set(0)
	d.allCharacters.Set(false)
	for _, v := range d.results {
		v.Set(nil)
	}
}

// Each post runs on the window thread in the same order as the replies.
// Cancellation leaves completed tools available and drops unfinished reads.
func (d *desk) receiveResult(accountID uint64, result queryResult) {
	d.ctx.Post(func() {
		if d.lifetime.Err() != nil {
			return
		}
		if d.accountID != 0 && d.accountID != accountID {
			d.clearQueries()
		}
		d.accountID = accountID
		if needsBalance(result.Tool) || result.Tool == keyBag {
			d.syncAccount()
		}
		d.results[result.Tool].Set(&result)
		d.loading[result.Tool].Set(false)
		p := d.progress.Peek()
		p.done++
		d.progress.Set(p)
	})
}

func (d *desk) query(list string) {
	d.unscheduleRead()
	if list == "all" {
		// Observe any completed scheduler run before publishing fresh results.
		d.syncLocal()
	}
	d.startRead(list, false)
}

func (d *desk) readWallet(mode readMode) {
	if d.working() || !d.connected.Peek() {
		return
	}
	d.syncLogin()
	if mode == automaticRead && d.accountID != 0 && d.session.freshProfile(d.account.Peek(), time.Now()) {
		return
	}
	d.work("同步铜币", func() (func(), error) {
		err := d.session.read(d.lifetime, mode, true, nil)
		id := d.session.account.accountID
		return func() {
			if err != nil {
				d.connectionFailed(err)
				return
			}
			if id != 0 {
				if d.accountID != 0 && d.accountID != id {
					d.clearQueries()
				}
				d.accountID = id
			}
		}, nil
	})
}

func (d *desk) startRead(list string, automatic bool) {
	if d.working() || !d.connected.Peek() {
		return
	}
	d.syncLogin()
	plan, err := selectTools(list)
	if err != nil {
		d.notice.Set(err.Error())
		return
	}
	if automatic {
		now := time.Now()
		plan = slices.DeleteFunc(plan, func(s toolSpec) bool { return d.cached(s, now) })
		if len(plan) == 0 {
			return
		}
	}
	for _, spec := range plan {
		d.loading[spec.Key].Set(true)
	}
	ctx, cancel := context.WithCancel(d.lifetime)
	d.queryCancel = cancel
	d.progress.Set(queryProgress{total: len(plan)})
	d.work("查询中", func() (func(), error) {
		defer cancel()
		report, err := d.session.query(ctx, plan, automatic, func(id uint64, result queryResult) {
			if ctx.Err() == nil {
				d.receiveResult(id, result)
			}
		})
		cancelled := ctx.Err() != nil
		return func() {
			d.queryCancel = nil
			for _, spec := range plan {
				d.loading[spec.Key].Set(false)
			}
			if cancelled {
				d.briefNotice("已取消查询")
				return
			}
			if err != nil {
				d.unscheduleRead()
				// A failed connection produced no per-tool replies. Do not let
				// an earlier successful batch suppress the next selection.
				for _, spec := range plan {
					d.results[spec.Key].Set(&queryResult{Tool: spec.Key, Checked: time.Now(), Error: err.Error()})
				}
				if len(plan) > 1 && d.page.Peek() == homePage {
					d.connectionFailed(err)
				} else if len(plan) > 1 {
					d.notice.Set(err.Error())
				}
				return
			}
			var failed []string
			for i, result := range report.Results {
				if result.Error != "" {
					failed = append(failed, plan[i].Title)
				}
			}
			if len(failed) > 0 && len(plan) > 1 {
				msg := strings.Join(failed, "、") + "查询失败，可在对应工具中查看原因"
				if d.page.Peek() == homePage {
					d.refreshError.Set(msg)
				} else {
					d.briefNotice(msg)
				}
			}
		}, nil
	})
}

func balanceText(value int, known bool) string {
	if !known {
		return "—"
	}
	return formatCoins(value)
}

func formatCoins(v int) string {
	str := fmt.Sprint(v)
	digits := strings.TrimPrefix(str, "-")
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	if v < 0 {
		return "-" + digits
	}
	return digits
}

func claimLabel(v AccountView, now time.Time) string {
	if v.Updated.IsZero() {
		return "待查询"
	}
	if !currentReviveDay(v.ReviveChecked, now) {
		return "待刷新"
	}
	return v.coins().describe().brief
}

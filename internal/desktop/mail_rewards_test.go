package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lq"
)

type mailFixture struct {
	box                 majsoul.Mailbox
	mailIDs             []uint32
	mailReads, bagReads int
	failAt              int
	onMailRead          func()
}

func (f *rewardFixture) Mailbox(context.Context) (majsoul.Mailbox, error) {
	f.mailReads++
	if f.onMailRead != nil {
		f.onMailRead()
	}
	if f.fault == "lost check" && len(f.mailIDs) > 0 {
		return majsoul.Mailbox{}, majsoul.ErrDisconnected
	}
	return majsoul.Mailbox{Total: f.box.Total, Pending: slices.Clone(f.box.Pending), TakenIDs: slices.Clone(f.box.TakenIDs)}, nil
}

func (f *rewardFixture) Bag(context.Context) ([]majsoul.Item, error) {
	f.bagReads++
	if f.fault == "bag unavailable" {
		return nil, majsoul.ErrDisconnected
	}
	return []majsoul.Item{{ID: 1, Count: uint32(len(f.mailIDs))}}, nil
}

func (f *rewardFixture) takeMail(id uint32) error {
	f.mailIDs = append(f.mailIDs, id)
	i := slices.IndexFunc(f.box.Pending, func(v majsoul.PendingMail) bool { return v.ID == id })
	if i < 0 || !f.box.Pending[i].ClaimableAt(ticketTime(162000)) {
		f.t.Fatal("invalid attachment request")
	}
	if f.failAt == 0 || f.failAt == len(f.mailIDs) {
		switch f.fault {
		case "lost receipt":
			return majsoul.ErrDisconnected
		case "rejected":
			return &majsoul.RPCError{Method: catalog.TakeAttachmentFromMail, Code: 555}
		case "still pending":
			return nil
		case "disappeared":
			f.box.Pending = slices.Delete(f.box.Pending, i, i+1)
			return nil
		}
	}
	f.box.Pending = slices.Delete(f.box.Pending, i, i+1)
	f.box.TakenIDs = append(f.box.TakenIDs, id)
	f.profile.Copper += 1000
	if f.fault == "lost after credit" {
		return context.DeadlineExceeded
	}
	return nil
}

func mailSample() majsoul.Mailbox {
	return majsoul.Mailbox{Total: 7, TakenIDs: []uint32{81}, Pending: []majsoul.PendingMail{
		{ID: 87, Slots: 1},
		{ID: 82, Slots: 1, ExpiresAt: ticketTime(162030)},
		{ID: 83, Slots: 2, ExpiresAt: ticketTime(162000)},
		{ID: 84, Slots: 3, ExpiresAt: ticketTime(162010)},
		{ID: 85, Slots: 1, CreatedAt: ticketTime(163000)},
	}}
}

func TestMailBothEntryPoints(t *testing.T) {
	eachEntry(t, func(t *testing.T, m Manager, tick bool) {
		s := newPathSession(t, 44000)
		s.box = mailSample()
		msg, err := s.run(m, tick, Settings{AutoBuyGifts: true, MonthTicket: true, MailAttachments: true})
		want := []string{catalog.PayMonthTicket, catalog.BuyFromZHP, catalog.BuyFromZHP, catalog.GainReviveCoin,
			catalog.TakeAttachmentFromMail, catalog.TakeAttachmentFromMail, catalog.TakeAttachmentFromMail}
		if err != nil || !slices.Equal(s.writes, want) || !slices.Equal(s.mailIDs, []uint32{84, 82, 87}) ||
			s.mailReads != 4 || s.bagReads != 1 || m.accountView().Balance != 35000 || !lastRun(m).OK || !strings.Contains(msg, "3 封") {
			t.Fatalf("order=%v ids=%v result=%q err=%v", s.writes, s.mailIDs, msg, err)
		}
		if len(s.grants) != 4 || !slices.Contains(s.grants, catalog.TakeAttachmentFromMail) {
			t.Fatal("unexpected permission")
		}
	})
	eachEntry(t, func(t *testing.T, m Manager, tick bool) {
		s := newPathSession(t, 44000)
		s.box = mailSample()
		if _, err := s.run(m, tick, Settings{}); err != nil || s.mailReads > 0 || s.bagReads > 0 || slices.Contains(s.grants, catalog.TakeAttachmentFromMail) {
			t.Fatal("disabled mail access", err)
		}
	})
}

func TestMailUncertainWritesSurviveRestart(t *testing.T) {
	for _, fault := range []string{"lost receipt", "still pending", "disappeared", "lost check"} {
		t.Run(fault, func(t *testing.T) {
			m := Manager{t.TempDir()}
			opts := Settings{MailAttachments: true}
			first := newPathSession(t, 45000)
			letter := majsoul.PendingMail{ID: 91726354, Slots: 2}
			first.box = majsoul.Mailbox{Total: 1, Pending: []majsoul.PendingMail{letter}}
			first.fault = fault
			_, err := first.run(m, false, opts)
			if !errors.Is(err, errMailUnconfirmed) || lastRun(m).OK || len(first.mailIDs) != 1 {
				t.Fatalf("uncertain: %v", err)
			}
			guard, err := m.mailGuard(42)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(guard.path)
			if err != nil || strings.Contains(string(b)+lastRun(m).Text, "91726354") {
				t.Fatal("mail ID leaked")
			}
			next := newPathSession(t, 45000)
			next.box = majsoul.Mailbox{Total: 2, Pending: []majsoul.PendingMail{letter, {ID: 15, Slots: 1}}}
			if _, err := next.run(m, true, opts); err == nil || !slices.Equal(next.mailIDs, []uint32{15}) {
				t.Fatal("resent or stalled", err, next.mailIDs)
			}
			again := newPathSession(t, 45000)
			again.box = majsoul.Mailbox{Total: 2, TakenIDs: []uint32{letter.ID, 15}}
			if _, err := again.run(m, false, opts); err != nil || len(again.mailIDs) != 0 {
				t.Fatal("already taken", err)
			}
			guard, err = m.mailGuard(42)
			if err != nil || len(guard.pending) != 0 {
				t.Fatal("guard not released")
			}
		})
	}
}

func TestMailStopsAndPreservesConfirmedResults(t *testing.T) {
	for _, fault := range []string{"lost receipt", "rejected", "lost after credit", "bag unavailable", "unknown protocol"} {
		t.Run(fault, func(t *testing.T) {
			s := newPathSession(t, 40000)
			s.box = mailSample()
			s.fault, s.failAt = fault, 2
			m := Manager{t.TempDir()}
			msg, err := s.run(m, false, Settings{MailAttachments: true})
			if err == nil || lastRun(m).OK {
				t.Fatal("false success")
			}
			confirmed, sends := 1, 2
			switch fault {
			case "bag unavailable":
				confirmed, sends = 3, 3
			case "lost after credit":
				sends = 1
			case "unknown protocol":
				confirmed, sends = 0, 0
			}
			if len(s.mailIDs) != sends || m.accountView().Balance != 40000+confirmed*1000 || confirmed > 0 && !strings.Contains(msg, "邮件") {
				t.Fatalf("unexpected result %s %v %v", msg, err, s.mailIDs)
			}
		})
	}
}

func TestMailRefusesStaleState(t *testing.T) {
	for _, fault := range []string{"settings", "playing", "guard unavailable"} {
		t.Run(fault, func(t *testing.T) {
			eachEntry(t, func(t *testing.T, m Manager, tick bool) {
				s := newPathSession(t, 44000)
				s.box = mailSample()
				s.onMailRead = func() {
					switch fault {
					case "settings":
						v, _ := m.settings()
						v.MailAttachments = false
						if err := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), v); err != nil {
							t.Fatal(err)
						}
					case "playing":
						s.game = &lq.GameConnectInfo{GameUuid: "synthetic"}
					case "guard unavailable":
						g, _ := m.mailGuard(42)
						if err := os.Mkdir(g.path, 0700); err != nil {
							t.Fatal(err)
						}
					}
				}
				if _, err := s.run(m, tick, Settings{MailAttachments: true}); err == nil || len(s.writes) > 0 {
					t.Fatal("unsafe write", err)
				}
			})
		})
	}
}

func TestMailManualRefreshAndRepeat(t *testing.T) {
	m := Manager{t.TempDir()}
	s := newPathSession(t, 24000)
	s.claimed = true
	s.box = majsoul.Mailbox{Total: 1, Pending: []majsoul.PendingMail{{ID: 55, Slots: 1}}}
	v, _ := m.settings()
	v.MailAttachments = true
	if err := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), v); err != nil {
		t.Fatal(err)
	}
	q := s.parked(m)
	first, err := q.runNow(t.Context(), v, q.identity, 42)
	if err != nil || first.mail == nil || first.bag == nil || first.revive == nil || first.revive.Data.(coinInfo).Balance != 25000 ||
		len(first.mail.Data.(mailSummary).Pending) != 0 || first.bag.Data.(bagInfo).Items[0].Count != 1 {
		t.Fatal("incomplete cache refresh", err)
	}
	if _, err = q.runNow(t.Context(), v, q.identity, 42); err != nil || len(s.mailIDs) != 1 || s.bagReads != 1 {
		t.Fatal("duplicate claim or inventory reload", err)
	}
}

func TestMailIgnoresChangesOutsideOriginalBatch(t *testing.T) {
	eachEntry(t, func(t *testing.T, m Manager, tick bool) {
		s := newPathSession(t, 5000)
		s.initial.Four.ID = 10301
		s.profile.FourPlayer.ID = 10301
		s.box = mailSample()
		s.onMailRead = func() {
			if s.mailReads == 2 {
				s.box.Pending = []majsoul.PendingMail{{ID: 82, Slots: 2}, {ID: 11, Slots: 1}}
			}
		}
		if _, err := s.run(m, tick, Settings{MailAttachments: true, AutoBuyGifts: true}); err != nil ||
			!slices.Equal(s.mailIDs, []uint32{84}) || len(s.writes) != 1 {
			t.Fatalf("changed item, new mail or ineligible rank: %v %v", s.writes, err)
		}
	})
}

func TestCoinFailureStopsBeforeMail(t *testing.T) {
	eachEntry(t, func(t *testing.T, m Manager, tick bool) {
		s := newPathSession(t, 5000)
		s.fault = "lost revive receipt"
		s.box = mailSample()
		if _, err := s.run(m, tick, Settings{MailAttachments: true}); err == nil || s.mailReads != 0 || !slices.Equal(s.writes, []string{catalog.GainReviveCoin}) {
			t.Fatal("continued after uncertain revive", err)
		}
	})
}

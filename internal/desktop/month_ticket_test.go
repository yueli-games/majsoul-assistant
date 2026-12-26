package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lq"
)

type ticketFixture struct {
	ticket func() (majsoul.MonthTicket, error)
	clock  func() (time.Time, error)
}

func (f ticketFixture) MonthTicket(context.Context) (majsoul.MonthTicket, error) { return f.ticket() }
func (f ticketFixture) ServerTime(context.Context) (time.Time, error)            { return f.clock() }

func ticketTime(sec uint64) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(int64(sec), 0).UTC()
}

func TestMonthTicketReward(t *testing.T) {
	const reset = uint64(20000*86400 - 3*3600)
	const get = catalog.FetchMonthTicketInfo
	const clock = catalog.FetchServerTime
	const claim = catalog.PayMonthTicket
	for _, tc := range []struct {
		name                                  string
		last, expiry, after                   uint64
		noTicket, paused, timeout, zeroReward bool
		steps                                 []string
		want                                  string
		wantErr                               bool
	}{
		{name: "no ticket", noTicket: true, steps: []string{get}},
		{name: "expired at reset", expiry: reset, steps: []string{get, clock}},
		{name: "already claimed at reset", last: reset, expiry: reset + 99, steps: []string{get, clock}, want: "月卡今天已领"},
		{name: "future timestamp", last: reset + 1, expiry: reset + 99, steps: []string{get, clock}, wantErr: true},
		{name: "previous game day", last: reset - 1, expiry: reset + 99, after: reset, steps: []string{get, clock, claim, get, clock}, want: "月卡已领 60 辉玉"},
		{name: "paused", expiry: reset + 99, paused: true, steps: []string{get, clock}, wantErr: true},
		{name: "write timeout", expiry: reset + 99, timeout: true, steps: []string{get, clock, claim}, wantErr: true},
		{name: "unchanged status", expiry: reset + 99, steps: []string{get, clock, claim, get, clock}, wantErr: true},
		{name: "missing reward amount", expiry: reset + 99, after: reset, zeroReward: true, steps: []string{get, clock, claim, get, clock}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			pushed, checked := false, false
			c := ticketFixture{
				ticket: func() (majsoul.MonthTicket, error) {
					calls = append(calls, get)
					if tc.noTicket {
						return majsoul.MonthTicket{}, nil
					}
					last := tc.last
					if pushed {
						last = tc.after
					}
					return majsoul.MonthTicket{ID: 2010, ExpiresAt: ticketTime(tc.expiry), LastClaimedAt: ticketTime(last)}, nil
				},
				clock: func() (time.Time, error) {
					calls = append(calls, clock)
					return ticketTime(reset), nil
				},
			}
			pay := func(context.Context) (*lq.ResPayMonthTicket, error) {
				calls = append(calls, claim)
				if pushed || !checked {
					t.Fatal("write must be checked and sent once")
				}
				pushed = true
				if tc.timeout {
					return nil, context.DeadlineExceeded
				}
				if tc.zeroReward {
					return &lq.ResPayMonthTicket{ResourceId: 2}, nil
				}
				return &lq.ResPayMonthTicket{ResourceId: 2, ResourceCount: 60}, nil
			}
			var observed []ticketInfo
			got, paid, err := claimMonthTicket(t.Context(), c, pay, func() error {
				checked = true
				if tc.paused {
					return errors.New("paused")
				}
				return nil
			}, func(v ticketInfo) { observed = append(observed, v) })
			if !tc.wantErr && (len(observed) != 1 || observed[0].Active != (tc.expiry > reset) ||
				observed[0].Claimed != (tc.last == reset || paid) || observed[0].Expires != tc.expiry) {
				t.Fatalf("unexpected home status: %+v", observed)
			}
			if got != tc.want || (err != nil) != tc.wantErr || !slices.Equal(calls, tc.steps) || paid != (pushed && !tc.wantErr) {
				t.Fatalf("got %q, %v, calls %v; want %q, error %t, calls %v", got, err, calls, tc.want, tc.wantErr, tc.steps)
			}
		})
	}
	if majsoul.SameGameDay(ticketTime(reset-1), ticketTime(reset)) {
		t.Fatal("UTC 21:00 must start a new game day")
	}
}

// The SDK validates the response's error field. Any such rejection must
// stop collection before a write and leave the server code visible.
func TestMonthTicketReadRejectionStopsClaim(t *testing.T) {
	for _, method := range []string{catalog.FetchMonthTicketInfo, catalog.FetchServerTime} {
		rejection := &majsoul.RPCError{Method: method, Code: 42}
		c := ticketFixture{
			ticket: func() (majsoul.MonthTicket, error) {
				if method == catalog.FetchMonthTicketInfo {
					return majsoul.MonthTicket{}, rejection
				}
				return majsoul.MonthTicket{ID: 2010, ExpiresAt: ticketTime(100)}, nil
			},
			clock: func() (time.Time, error) {
				if method != catalog.FetchServerTime {
					t.Fatal("unexpected clock check")
				}
				return time.Time{}, rejection
			},
		}
		_, paid, err := claimMonthTicket(t.Context(), c, func(context.Context) (*lq.ResPayMonthTicket, error) {
			t.Fatal("attempted a write after a failed query")
			return nil, nil
		}, nil, nil)
		if paid || err == nil || !strings.Contains(err.Error(), "42") {
			t.Fatalf("%s: %v", method, err)
		}
	}
}

func TestMonthTicketDefaultOffAndPersists(t *testing.T) {
	m := Manager{t.TempDir()}
	s, err := m.settings()
	if err != nil || s.MonthTicket {
		t.Fatalf("default: %+v, %v", s, err)
	}
	s.MonthTicket = true
	if err = m.save(s); err != nil {
		t.Fatal(err)
	}
	s, err = m.settings()
	if err != nil || !s.MonthTicket {
		t.Fatalf("saved: %+v, %v", s, err)
	}
}

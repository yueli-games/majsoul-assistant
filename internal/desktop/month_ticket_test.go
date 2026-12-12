package desktop

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestMonthTicketReward(t *testing.T) {
	const reset = uint64(20000*86400 - 3*3600)
	const get = "Lobby.fetchMonthTicketInfo"
	const clock = "Lobby.fetchServerTime"
	const claim = "Lobby.payMonthTicket"
	for _, tc := range []struct {
		name                                  string
		last, expiry, after                   uint64
		noTicket, paused, timeout, zeroReward bool
		steps                                 []string
		want                                  string
		wantErr                               bool
	}{
		{name: "no ticket", noTicket: true, steps: []string{get}, want: "无有效月卡"},
		{name: "expired at reset", expiry: reset, steps: []string{get, clock}, want: "无有效月卡"},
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
			rpc := func(_ context.Context, method string, payload []byte) (Fields, error) {
				calls = append(calls, method)
				if len(payload) != 0 {
					t.Fatal("unexpected payload")
				}
				switch method {
				case get:
					if tc.noTicket {
						return Fields{}, nil
					}
					last := tc.last
					if pushed {
						last = tc.after
					}
					return decode(bb(1, joinBytes(vv(1, 2010), vv(2, tc.expiry), vv(3, last))))
				case clock:
					return decode(vv(1, reset))
				case claim:
					if pushed || !checked {
						t.Fatal("write must be checked and sent once")
					}
					pushed = true
					if tc.timeout {
						return nil, errors.New("timeout")
					}
					if tc.zeroReward {
						return decode(vv(2, 2))
					}
					return decode(joinBytes(vv(2, 2), vv(3, 60)))
				default:
					t.Fatalf("unexpected method %s", method)
					return nil, nil
				}
			}
			got, _, err := claimMonthTicket(context.Background(), rpc, func() error {
				checked = true
				if tc.paused {
					return errors.New("paused")
				}
				return nil
			})
			if got != tc.want || (err != nil) != tc.wantErr || !reflect.DeepEqual(calls, tc.steps) {
				t.Fatalf("got %q, %v, calls %v; want %q, error %t, calls %v", got, err, calls, tc.want, tc.wantErr, tc.steps)
			}
		})
	}
	if rewardDay(reset-1)+1 != rewardDay(reset) {
		t.Fatal("UTC 21:00 must start a new game day")
	}
}

func TestMonthTicketReadErrorsUseFieldTwo(t *testing.T) {
	f, err := decode(joinBytes(bb(1, vv(1, 2010)), bb(2, vv(1, 42))))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"Lobby.fetchMonthTicketInfo", "Lobby.fetchServerTime"} {
		if got := rpcError(f, m); got == nil || !strings.Contains(got.Error(), "42") {
			t.Fatalf("%s: %v", m, got)
		}
	}
	f, err = decode(bb(1, vv(1, 2010)))
	if err != nil {
		t.Fatal(err)
	}
	if err = rpcError(f, "Lobby.fetchMonthTicketInfo"); err != nil {
		t.Fatalf("ticket id treated as server error: %v", err)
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

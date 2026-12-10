package desktop

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

func TestRouteRecoveryOnlyOnRetiredEndpoint(t *testing.T) {
	old := gatewayConfig{"0.11.250.w", "https://old.maj-soul.com"}
	next := gatewayConfig{"0.11.252.w", "https://new.maj-soul.com"}
	for _, tc := range []struct {
		name   string
		err    error
		update gatewayConfig
		reads  int
		loads  int
	}{
		{"normal", nil, next, 1, 0},
		{"offline", context.DeadlineExceeded, next, 1, 0},
		{"maintenance", errors.New("maintenance"), next, 1, 0},
		{"rate limit", &publicHTTPError{http.StatusTooManyRequests}, next, 1, 0},
		{"retired and moved", &publicHTTPError{http.StatusGone}, next, 2, 1},
		{"missing and unchanged", &publicHTTPError{http.StatusNotFound}, old, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads, loads := 0, 0
			got, err := routeWithRecovery(context.Background(), old, func(_ context.Context, c gatewayConfig) (route, error) {
				reads++
				if c == old && tc.err != nil {
					return route{}, tc.err
				}
				return route{ID: "ok"}, nil
			}, func(context.Context) (gatewayConfig, error) {
				loads++
				return tc.update, nil
			})
			if reads != tc.reads || loads != tc.loads {
				t.Fatalf("reads=%d loads=%d", reads, loads)
			}
			if wantSuccess := tc.err == nil || tc.reads == 2; (err == nil && got.ID == "ok") != wantSuccess {
				t.Fatal(got, err)
			}
		})
	}
}

func TestLoginVersionRejectionIsTyped(t *testing.T) {
	f, err := decode(bb(1, vv(1, 151)))
	if err != nil {
		t.Fatal(err)
	}
	var reject *serverRejection
	if err := rpcError(f, "Lobby.login"); !errors.As(err, &reject) || reject.code != 151 {
		t.Fatal(err)
	}
}

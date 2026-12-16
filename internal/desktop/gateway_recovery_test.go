package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
)

func TestRouteRecoveryOnlyOnRetiredEndpoint(t *testing.T) {
	old := majsoul.Gateway{Web: "0.11.250.w", URL: "https://old.maj-soul.com", Package: catalog.PackageVersion}
	next := majsoul.Gateway{Web: "0.11.252.w", URL: "https://new.maj-soul.com", Package: catalog.PackageVersion}
	for _, tc := range []struct {
		name   string
		err    error
		update majsoul.Gateway
		reads  int
		loads  int
	}{
		{"normal", nil, next, 1, 0},
		{"login rejected", &majsoul.RPCError{Method: catalog.Login, Code: 151}, next, 1, 0},
		{"lost connection", majsoul.ErrDisconnected, next, 1, 0},
		{"offline", context.DeadlineExceeded, next, 1, 0},
		{"maintenance", majsoul.ErrMaintenance, next, 1, 0},
		{"rate limit", fmt.Errorf("%w (HTTP 429)", majsoul.ErrGateway), next, 1, 0},
		{"retired and moved", fmt.Errorf("%w (HTTP 410)", majsoul.ErrRouteRetired), next, 2, 1},
		{"missing and unchanged", fmt.Errorf("%w (HTTP 404)", majsoul.ErrRouteRetired), old, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads, loads := 0, 0
			got, err := routeWithRecovery(context.Background(), old, func(_ context.Context, c majsoul.Gateway) (string, error) {
				reads++
				if c == old && tc.err != nil {
					return "", tc.err
				}
				return "ok", nil
			}, func(context.Context) (majsoul.Gateway, error) {
				loads++
				return tc.update, nil
			})
			if reads != tc.reads || loads != tc.loads {
				t.Fatalf("reads=%d loads=%d", reads, loads)
			}
			if wantSuccess := tc.err == nil || tc.reads == 2; (err == nil && got == "ok") != wantSuccess {
				t.Fatal(got, err)
			}
		})
	}
}

func TestLoginVersionRejectionRefreshesConfigOnly(t *testing.T) {
	for _, tc := range []struct {
		method  string
		code    uint32
		refresh int
	}{
		{catalog.Login, 151, 1},
		{catalog.Login, 42, 0},
		{catalog.FetchAccountInfo, 151, 0},
	} {
		refresh := 0
		err := loginFailure(t.Context(), fmt.Errorf("login: %w", &majsoul.RPCError{Method: tc.method, Code: tc.code}),
			func(context.Context) (majsoul.Gateway, error) {
				refresh++
				return majsoul.Gateway{}, nil
			})
		if err == nil || !strings.Contains(err.Error(), fmt.Sprint(tc.code)) || refresh != tc.refresh {
			t.Fatalf("method=%s code=%d refresh=%d err=%v", tc.method, tc.code, refresh, err)
		}
	}
	if !errors.Is(gameError(majsoul.ErrSignedOut), errOtherLogin) {
		t.Fatal("sign-out must block automatic login")
	}
}

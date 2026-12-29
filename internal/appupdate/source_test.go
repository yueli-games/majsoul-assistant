package appupdate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/yueli-games/majsoul-assistant/internal/updatefeed"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeRelease(t *testing.T, payload []byte) (ed25519.PublicKey, []byte) {
	t.Helper()
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(payload)
	r := updatefeed.Release{Version: "1.2.3", Notes: "本地更新测试", Assets: map[string]updatefeed.Asset{}}
	for _, target := range updatefeed.Targets() {
		r.Assets[target] = updatefeed.Asset{Size: int64(len(payload)), Digest: hex.EncodeToString(sum[:])}
	}
	index, e := updatefeed.Sign(r, key)
	if e != nil {
		t.Fatal(e)
	}
	return pub, index
}

func response(status int, b []byte) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b)), Header: http.Header{}}
}

func TestPinnedSourceAndVerifiedInstall(t *testing.T) {
	const target = "darwin-arm64"
	good := []byte("archive contents")
	pub, index := fakeRelease(t, good)
	for _, channel := range []Channel{GitHub, Proxy} {
		for _, tc := range []string{"ok", "truncated", "corrupt", "oversize", "cancel", "busy"} {
			t.Run(string(channel)+"/"+tc, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				requests := 0
				archive := updatefeed.ArchiveURL("1.2.3", target)
				c := &http.Client{CheckRedirect: channel.redirect, Transport: transport(func(req *http.Request) (*http.Response, error) {
					requests++
					if req.Method != "GET" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" || req.Header.Get("Referer") != "" {
						t.Fatal("unsafe headers")
					}
					switch req.URL.String() {
					case channel.prefix() + updatefeed.Latest:
						rsp := response(302, nil)
						rsp.Header.Set("Location", channel.prefix()+updatefeed.Releases+"download/v1.2.3/"+updatefeed.Filename)
						return rsp, nil
					case channel.prefix() + updatefeed.Releases + "download/v1.2.3/" + updatefeed.Filename:
						return response(200, index), nil
					case channel.prefix() + archive:
						body := bytes.Clone(good)
						switch tc {
						case "truncated":
							body = body[:len(body)-1]
						case "oversize":
							body = append(body, 1)
						case "corrupt":
							body[0] ^= 1
						case "cancel":
							cancel()
						}
						rsp := response(200, body)
						rsp.ContentLength = -1
						return rsp, nil
					}
					t.Fatalf("unexpected route %s", req.URL)
					return nil, ErrNetwork
				})}
				s := &source{channel: channel, key: pub, client: c, target: target}
				reader, e := s.Manifest(ctx, false)
				if e != nil {
					t.Fatal(e)
				}
				defer reader.Close()
				var meta struct {
					Version, Notes, URL, Signature string
					Size                           int64
				}
				if err := json.NewDecoder(reader).Decode(&meta); err != nil || meta.Version != "1.2.3" || meta.Notes == "" || meta.URL != archive || meta.Size != int64(len(good)) || meta.Signature == "" {
					t.Fatal(meta, err)
				}
				if _, err := s.Open(ctx, archive); !errors.Is(err, ErrArchive) {
					t.Fatal("archive opened before verification")
				}
				gated, installed := false, false
				o := Offer{src: s, install: func(ctx context.Context, _ func(int64, int64)) error {
					if !gated {
						t.Fatal("used file before account lock")
					}
					if _, e := s.Open(ctx, archive+"?other"); e == nil {
						t.Fatal("opened a different archive")
					}
					f, e := s.Open(ctx, archive)
					if e != nil {
						t.Fatal(e)
					}
					got, e := io.ReadAll(f)
					if e != nil || !bytes.Equal(good, got) {
						t.Fatal("different file", e)
					}
					f.Close()
					installed = true
					return nil
				}}
				busy := errors.New("busy")
				err := o.Install(ctx, nil, func() error {
					gated = true
					if tc == "busy" {
						return busy
					}
					return nil
				})
				switch tc {
				case "ok":
					if err != nil || !installed {
						t.Fatal(err)
					}
				case "busy":
					if !errors.Is(err, busy) || installed {
						t.Fatal(err)
					}
				case "cancel":
					if !errors.Is(err, context.Canceled) || installed || gated {
						t.Fatal(err)
					}
				default:
					if !errors.Is(err, ErrArchive) || installed || gated {
						t.Fatal("untrusted download reached the install gate", err)
					}
				}
				if requests != 3 || s.prepared != nil {
					t.Fatal("unexpected network count or retained handle", requests)
				}
			})
		}
	}
}

func TestInvalidIndexNeverDownloads(t *testing.T) {
	pub, good := fakeRelease(t, []byte("good"))
	_, foreign := fakeRelease(t, []byte("foreign"))
	var env struct{ Payload, Signature []byte }
	if e := json.Unmarshal(good, &env); e != nil {
		t.Fatal(e)
	}
	env.Payload = bytes.ReplaceAll(env.Payload, []byte("1.2.3"), []byte("9.9.9"))
	changed, _ := json.Marshal(env)
	for _, tc := range []struct {
		name   string
		status int
		data   []byte
		want   error
	}{
		{"no feed", 404, nil, ErrNotPublished}, {"down", 503, nil, ErrNetwork}, {"partial", 206, nil, ErrNetwork},
		{"html", 200, []byte("<html>"), updatefeed.ErrInvalid}, {"too large", 200, make([]byte, updatefeed.MaxIndex+1), updatefeed.ErrInvalid},
		{"other key", 200, foreign, updatefeed.ErrInvalid}, {"changed version", 200, changed, updatefeed.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s := source{key: pub, channel: Proxy, target: "windows-amd64", client: &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Host != "ghproxy.net" {
					t.Fatal("channel switch")
				}
				return response(tc.status, tc.data), nil
			})}}
			if r, e := s.Manifest(t.Context(), false); !errors.Is(e, tc.want) || r != nil || calls != 1 || s.archive != "" {
				t.Fatal(e, calls)
			}
		})
	}
}

func TestDownloadBoundaries(t *testing.T) {
	for _, c := range []Channel{GitHub, Proxy} {
		for _, raw := range []string{
			"http://github.com/yueli-games/majsoul-assistant/releases/latest/download/" + updatefeed.Filename,
			"https://example.org/path", "https://github.com@ghproxy.net/test", "https://github.com.evil.invalid/a",
			"https://127.0.0.1/file", "https://github.com:444/path", c.prefix() + updatefeed.Latest + "?path=x",
			c.prefix() + strings.Replace(updatefeed.Latest, updatefeed.Repository, "someone/other", 1),
			c.prefix() + updatefeed.Releases + "download/v2.0.0/other.tar.gz",
			c.prefix() + updatefeed.Releases + "download/v1.0.0/../" + updatefeed.Filename,
		} {
			u, e := url.Parse(raw)
			if e == nil && c.permits(u) {
				t.Fatal("untrusted redirect accepted", raw)
			}
		}
	}
	cdn, _ := url.Parse("https://release-assets.githubusercontent.com/path?public=1")
	direct, _ := url.Parse(updatefeed.Latest)
	mirror, _ := url.Parse(proxyRoot + updatefeed.Latest)
	if !GitHub.permits(cdn) || Proxy.permits(cdn) || Proxy.permits(direct) || GitHub.permits(mirror) {
		t.Fatal("channel origin not isolated")
	}
}

func TestUpdatePreservesScheduledPath(t *testing.T) {
	for _, tc := range []struct {
		platform, executable string
		ok                   bool
	}{
		{"darwin", "应用/雀魂助手.app/Contents/MacOS/MajsoulAssistant", true},
		{"darwin", "应用/已改名.app/Contents/MacOS/MajsoulAssistant", true},
		{"darwin", "bin/MajsoulAssistant", false},
		{"darwin", "旧版.app/Contents/MacOS/renamed", false},
		{"windows", "App/Majsoul-Assistant.EXE", true},
		{"windows", "App/renamed.exe", false},
		{"linux", "bin/majsoul-assistant", true},
		{"linux", "bin/Majsoul-Assistant", false},
		{"other", "bin/majsoul-assistant", false},
	} {
		if validTarget(tc.executable, tc.platform) != tc.ok {
			t.Errorf("unexpected update eligibility on %s for %s", tc.platform, tc.executable)
		}
	}
}

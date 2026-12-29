// Package appupdate adapts authenticated release metadata to MyGo's updater.
package appupdate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/netproxy"
	"github.com/yueli-games/majsoul-assistant/internal/updatefeed"
)

type Channel string

const (
	GitHub    Channel = "gh"
	Proxy     Channel = "ghproxy"
	proxyRoot         = "https://ghproxy.net/"
)

func (c Channel) Valid() bool { return c == GitHub || c == Proxy }

func (c Channel) prefix() string {
	if c == Proxy {
		return proxyRoot
	}
	return ""
}

var (
	ErrUnavailable  = errors.New("此版本或安装位置不支持在线更新，请从发布页下载安装")
	ErrNotPublished = errors.New("该渠道暂未提供更新清单，请稍后再试")
	ErrNetwork      = errors.New("下载连接失败，请检查网络或手动切换渠道")
	ErrArchive      = errors.New("更新包校验未通过，已停止安装")
	ErrInstall      = errors.New("未能安装，请检查磁盘空间及安装目录权限")
)

// GitHub redirects latest to a tag and then to its asset store. The mirror
// must keep both requests on its own origin. Do not forward a signed redirect
// to a third party or allow the manifest to pick another repository.
func (c Channel) permits(u *url.URL) bool {
	if u == nil || !c.Valid() || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.RawPath != "" {
		return false
	}
	if c == GitHub && (u.Host == "release-assets.githubusercontent.com" || u.Host == "objects.githubusercontent.com") {
		return true
	}
	prefix := c.prefix() + updatefeed.Releases
	if !strings.HasPrefix(u.String(), prefix) || u.RawQuery != "" || u.ForceQuery {
		return false
	}
	path := strings.TrimPrefix(u.String(), prefix)
	if path == "latest/download/"+updatefeed.Filename {
		return true
	}
	parts := strings.Split(path, "/")
	if len(parts) != 3 || parts[0] != "download" || !strings.HasPrefix(parts[1], "v") || !updatefeed.Stable(parts[1][1:]) {
		return false
	}
	if parts[2] == updatefeed.Filename {
		return true
	}
	for _, target := range updatefeed.Targets() {
		if parts[2] == updatefeed.ArchiveName(parts[1][1:], target) {
			return true
		}
	}
	return false
}

func (c Channel) redirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || !c.permits(req.URL) {
		return ErrNetwork
	}
	req.Header.Del("Referer")
	return nil
}

// The downloader has no game credentials, cookies or GitHub token. Respect
// system proxy preferences, but never change the chosen distribution channel.
func newClient(c Channel) *http.Client {
	tr := netproxy.Transport().Clone()
	tr.ResponseHeaderTimeout = 18 * time.Second
	tr.DisableCompression = true
	tr.IdleConnTimeout = 20 * time.Second
	return &http.Client{Transport: tr, CheckRedirect: c.redirect}
}

type source struct {
	client  *http.Client
	channel Channel
	target  string
	key     ed25519.PublicKey
	archive string
	asset   updatefeed.Asset
	// Install supplies a local, already verified file. No game lock is
	// needed while checking or downloading an update.
	prepared io.Reader
}

func (s *source) get(ctx context.Context, raw string) (io.ReadCloser, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.channel.prefix()+raw, nil)
	if err != nil || !s.channel.permits(req.URL) {
		return nil, 0, ErrNetwork
	}
	req.Header.Set("User-Agent", "majsoul-assistant-updater")
	req.Header.Set("Cache-Control", "no-cache")
	rsp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, 0, ErrNetwork
	}
	if rsp.StatusCode != http.StatusOK {
		rsp.Body.Close()
		if rsp.StatusCode == http.StatusNotFound && raw == updatefeed.Latest {
			return nil, 0, ErrNotPublished
		}
		return nil, 0, ErrNetwork
	}
	return rsp.Body, rsp.ContentLength, nil
}

// Manifest is called once per check. MyGo retains this exact source in the
// resulting Update, so switching channels cannot splice two releases.
func (s *source) Manifest(ctx context.Context, prereleases bool) (io.ReadCloser, error) {
	if prereleases || s.archive != "" {
		return nil, updatefeed.ErrInvalid
	}
	body, n, err := s.get(ctx, updatefeed.Latest)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	if n > updatefeed.MaxIndex {
		return nil, updatefeed.ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(body, updatefeed.MaxIndex+1))
	if err != nil {
		return nil, ErrNetwork
	}
	rel, err := updatefeed.Verify(b, s.key)
	if err != nil {
		return nil, err
	}
	a, ok := rel.Assets[s.target]
	if !ok {
		return nil, ErrUnavailable
	}
	s.archive = updatefeed.ArchiveURL(rel.Version, s.target)
	s.asset = a
	data, err := json.Marshal(struct {
		Version   string `json:"version"`
		Notes     string `json:"notes"`
		URL       string `json:"url"`
		Size      int64  `json:"size"`
		Signature string `json:"signature"`
	}{rel.Version, rel.Notes, s.archive, a.Size, a.Signature})
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (s *source) Open(_ context.Context, raw string) (io.ReadCloser, error) {
	if s.prepared == nil || raw == "" || raw != s.archive {
		return nil, ErrArchive
	}
	reader := s.prepared
	s.prepared = nil
	return io.NopCloser(reader), nil
}

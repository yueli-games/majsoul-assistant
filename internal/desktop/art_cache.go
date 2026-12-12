package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Public display metadata is pinned at build time. Neither the contents of
// an account nor a server reply can change the list or construct a URL.
type pictureSpec struct {
	Character uint64 `json:"character,omitempty"`
	Name      string `json:"name,omitempty"`
	Path      string `json:"path"`
	Digest    string `json:"sha256"`
}

const (
	galleryOrigin = "https://files.riichi.moe/mjg/game%20resources%20and%20tools/Mahjong%20Soul/unity_raw/extracted/MyAssets/"
	pictureLimit  = 2 << 20
	copperPicture = copperID
	jadePicture   = 100001
)

var galleryPathPattern = regexp.MustCompile(`^(deco/character/[a-zA-Z0-9_-]+/smallhead/smallhead|extendRes/items/[a-z_]+/[a-zA-Z0-9_-]+)\.png$`)

func galleryDirectory() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", errors.New("无法定位本机图鉴缓存")
	}
	return filepath.Join(base, "majsoul-assistant", "gallery"), nil
}

func galleryCatalog() []pictureSpec {
	indexed := make(map[string]pictureSpec, len(artwork))
	for _, v := range artwork {
		indexed[v.Digest] = v
	}
	entries := make([]pictureSpec, 0, len(indexed))
	for _, v := range indexed {
		entries = append(entries, v)
	}
	slices.SortFunc(entries, func(a, b pictureSpec) int { return strings.Compare(a.Path, b.Path) })
	return entries
}

func galleryPresent(dir string, entries []pictureSpec) bool {
	if dir == "" {
		return false
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	present := make(map[string]bool, len(files))
	for _, f := range files {
		if f.Type().IsRegular() {
			present[f.Name()] = true
		}
	}
	for _, v := range entries {
		if !present[v.Digest+".png"] {
			return false
		}
	}
	return true
}

func verifiedPNG(r io.Reader, digest string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, pictureLimit+1))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if len(data) > pictureLimit || hex.EncodeToString(sum[:]) != digest {
		return nil, errors.New("图鉴文件校验未通过")
	}
	size, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width > 512 || size.Height > 512 {
		return nil, errors.New("图鉴图片格式不符")
	}
	return data, nil
}

func localPicture(dir string, spec pictureSpec) ([]byte, error) {
	if dir == "" || spec.Digest == "" {
		return nil, os.ErrNotExist
	}
	f, err := os.Open(filepath.Join(dir, spec.Digest+".png"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return verifiedPNG(f, spec.Digest)
}

func cachePicture(ctx context.Context, client *http.Client, dir string, spec pictureSpec) error {
	if _, err := localPicture(dir, spec); err == nil {
		return nil
	}
	if !galleryPathPattern.MatchString(spec.Path) {
		return errors.New("图鉴路径无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, galleryOrigin+spec.Path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "image/png")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("图站返回 HTTP %d", res.StatusCode)
	}
	data, err := verifiedPNG(res.Body, spec.Digest)
	if err != nil {
		return err
	}
	return atomic(filepath.Join(dir, spec.Digest+".png"), data)
}

// Download only on an explicit cache action. All machines use the same
// catalog. A cancelled download leaves only complete, verified PNGs.
// The next explicit action will check those files instead of refetching.
func cacheGallery(ctx context.Context, progress func(int, int)) error {
	dir, err := galleryDirectory()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	client := &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	entries := galleryCatalog()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var mu sync.Mutex
	var wg sync.WaitGroup
	count := 0
	const workers = 3
	for worker := range workers {
		wg.Go(func() {
			for i := worker; i < len(entries); i += workers {
				if ctx.Err() != nil {
					return
				}
				spec := entries[i]
				if err := cachePicture(ctx, client, dir, spec); err != nil {
					cancel(fmt.Errorf("图鉴缓存中断（%s）%w", filepath.Base(spec.Path), err))
					return
				}
				mu.Lock()
				count++
				progress(count, len(entries))
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return context.Cause(ctx)
}

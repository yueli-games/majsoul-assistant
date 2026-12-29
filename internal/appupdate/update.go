package appupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/yueli-games/majsoul-assistant/internal/updatefeed"
)

// Injected alongside MyGo's production, version, feed, and key flags.
var version, publicKey string

func Version() string { return version }
func Configured() bool {
	_, err := updatefeed.PublicKey(publicKey)
	return err == nil && updatefeed.Stable(version)
}

type Offer struct {
	Version, Notes string
	Channel        Channel
	Bytes          int64
	install        func(context.Context, func(int64, int64)) error
	src            *source
	mu             sync.Mutex
}

// MyGo exposes a process-wide source selector. Only selection and Check
// share it. MyGo pins the source on each offer until installation.
var checking sync.Mutex

// On Windows and Linux renaming the executable would leave shortcuts
// and scheduled jobs launching the old file. macOS replaces the bundle.
func validTarget(path, platform string) bool {
	switch platform {
	case "darwin":
		macOS := filepath.Dir(path)
		contents := filepath.Dir(macOS)
		return filepath.Base(path) == "MajsoulAssistant" && filepath.Base(macOS) == "MacOS" &&
			filepath.Base(contents) == "Contents" && strings.HasSuffix(filepath.Dir(contents), ".app")
	case "windows":
		return strings.EqualFold(filepath.Base(path), "majsoul-assistant.exe")
	case "linux":
		return filepath.Base(path) == "majsoul-assistant"
	}
	return false
}

func Check(ctx context.Context, channel Channel) (*Offer, error) {
	checking.Lock()
	defer checking.Unlock()
	exe, err := os.Executable()
	if err != nil || !validTarget(exe, runtime.GOOS) || !channel.Valid() || !Configured() {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	key, _ := updatefeed.PublicKey(publicKey)
	s := &source{client: newClient(channel), channel: channel, key: key, target: runtime.GOOS + "-" + runtime.GOARCH}
	defer s.client.CloseIdleConnections()
	mygo.App.SetVersion(version)
	mygo.Updater.SetSource(s)
	defer mygo.Updater.SetSource(nil)
	up, err := mygo.Updater.Check(ctx)
	if errors.Is(err, mygo.ErrUpdatesDisabled) {
		return nil, ErrUnavailable
	}
	if err != nil || up == nil {
		return nil, err
	}
	return &Offer{Version: up.Version, Notes: up.Notes, Channel: channel, Bytes: s.asset.Size, src: s, install: up.Install}, nil
}

type progressWriter struct {
	report       func(int64, int64)
	count, total int64
	last         time.Time
}

func (w *progressWriter) Write(b []byte) (int, error) {
	w.count += int64(len(b))
	if w.report != nil && (w.count == w.total || time.Since(w.last) > 100*time.Millisecond) {
		w.report(min(w.count, w.total), w.total)
		w.last = time.Now()
	}
	return len(b), nil
}

func (s *source) download(ctx context.Context, f *os.File, report func(int64, int64)) error {
	defer s.client.CloseIdleConnections()
	body, n, err := s.get(ctx, s.archive)
	if err != nil {
		return err
	}
	defer body.Close()
	size := s.asset.Size
	if size <= 0 || size > updatefeed.MaxArchive || n >= 0 && n != size {
		return ErrArchive
	}
	sum := sha256.New()
	progress := &progressWriter{report: report, total: size}
	n, err = io.Copy(io.MultiWriter(f, sum, progress), io.LimitReader(body, size+1))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		var fileErr *os.PathError
		if errors.As(err, &fileErr) {
			return ErrInstall
		}
		return ErrNetwork
	}
	if n != size || hex.EncodeToString(sum.Sum(nil)) != s.asset.Digest {
		return ErrArchive
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return ErrInstall
	}
	return nil
}

// Install downloads into a private temporary file. The caller's gate is
// entered only after the entire download has passed the signed digest check.
// The caller owns that gate through application shutdown. MyGo re-reads the
// same file handle and verifies its Ed25519 signature before extraction.
func (o *Offer) Install(ctx context.Context, progress func(int64, int64), enter func() error) error {
	if o == nil || o.src == nil || enter == nil || o.install == nil || !o.mu.TryLock() {
		return ErrUnavailable
	}
	defer o.mu.Unlock()
	f, err := os.CreateTemp("", "majsoul-assistant-update-*.tar.gz")
	if err != nil {
		return ErrInstall
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = o.src.download(ctx, f, progress); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = enter(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	o.src.prepared = f
	defer func() { o.src.prepared = nil }()
	if err = o.install(ctx, nil); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrInstall
	}
	return nil
}

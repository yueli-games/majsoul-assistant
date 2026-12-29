// Package updatefeed defines the small signed index shared by the publisher
// and the app. Download locations are derived locally, never supplied by a mirror.
package updatefeed

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	Repository = "yueli-games/majsoul-assistant"
	Releases   = "https://github.com/" + Repository + "/releases/"
	Filename   = "majsoul-update.json"
	Latest     = Releases + "latest/download/" + Filename
	MaxIndex   = 64 << 10
	MaxArchive = 128 << 20
	domain     = Repository + "/updates/v1\n"
)

var (
	ErrInvalid = errors.New("更新清单或签名不正确，已停止更新")
	stable     = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
)

func Stable(version string) bool { return stable.MatchString(version) }

func Targets() [3]string { return [3]string{"darwin-arm64", "windows-amd64", "linux-amd64"} }

func ArchiveName(version, target string) string {
	return fmt.Sprintf("majsoul-assistant-v%s-update-%s.tar.gz", version, target)
}

func ArchiveURL(version, target string) string {
	return Releases + "download/v" + version + "/" + ArchiveName(version, target)
}

type Asset struct {
	Size      int64  `json:"size"`
	Digest    string `json:"sha256"`
	Signature string `json:"signature"`
}

type Release struct {
	Version string           `json:"version"`
	Notes   string           `json:"notes"`
	Assets  map[string]Asset `json:"assets"`
}

// This outer signature authenticates the platform, version, notes, size,
// and digest together. MyGo also checks the downloaded archive independently.
type envelope struct {
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}

func PublicKey(text string) (ed25519.PublicKey, error) {
	b, e := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(text))
	if e != nil || len(b) != ed25519.PublicKeySize {
		return nil, ErrInvalid
	}
	return ed25519.PublicKey(b), nil
}

func (r Release) valid(key ed25519.PublicKey) bool {
	if !Stable(r.Version) || !utf8.ValidString(r.Notes) || len(r.Notes) > 8192 || strings.TrimSpace(r.Notes) == "" || len(r.Assets) != len(Targets()) {
		return false
	}
	for _, target := range Targets() {
		a := r.Assets[target]
		if a.Size <= 0 || a.Size > MaxArchive || len(a.Digest) != 64 {
			return false
		}
		digest, e := hex.DecodeString(a.Digest)
		sig, err := base64.StdEncoding.Strict().DecodeString(a.Signature)
		if e != nil || err != nil || !ed25519.Verify(key, digest, sig) {
			return false
		}
	}
	return true
}

// Sign runs only on the publishing Mac, after the package list has been
// checked against the local archive and the selected GitHub Actions run.
func Sign(r Release, key ed25519.PrivateKey) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, ErrInvalid
	}
	r.Assets = maps.Clone(r.Assets)
	for target, a := range r.Assets {
		digest, err := hex.DecodeString(a.Digest)
		if err != nil || len(digest) != 32 {
			return nil, ErrInvalid
		}
		a.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, digest))
		r.Assets[target] = a
	}
	if !r.valid(key.Public().(ed25519.PublicKey)) {
		return nil, ErrInvalid
	}
	b, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{Payload: b, Signature: ed25519.Sign(key, append([]byte(domain), b...))})
}

func Verify(b []byte, key ed25519.PublicKey) (Release, error) {
	var env envelope
	var r Release
	if len(key) != ed25519.PublicKeySize || len(b) > MaxIndex || json.Unmarshal(b, &env) != nil ||
		!ed25519.Verify(key, append([]byte(domain), env.Payload...), env.Signature) ||
		json.Unmarshal(env.Payload, &r) != nil || !r.valid(key) {
		return Release{}, ErrInvalid
	}
	return r, nil
}

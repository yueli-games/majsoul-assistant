package updatefeed

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestReleaseScope(t *testing.T) {
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	r := Release{Version: "1.12.3", Notes: "公开更新", Assets: map[string]Asset{}}
	for _, platform := range Targets() {
		digest := sha256.Sum256([]byte(platform))
		r.Assets[platform] = Asset{Size: 33, Digest: hex.EncodeToString(digest[:])}
	}
	data, e := Sign(r, priv)
	if e != nil {
		t.Fatal(e)
	}
	release, e := Verify(data, pub)
	if e != nil || release.Version != r.Version || len(release.Assets) != 3 {
		t.Fatal(e)
	}
	for _, target := range Targets() {
		a := release.Assets[target]
		if a.Signature == "" || a.Digest != r.Assets[target].Digest || r.Assets[target].Signature != "" {
			t.Fatal("unexpected asset mapping")
		}
	}
	for _, bad := range []string{"", "v1.2.3", "1.2.3-rc1", "1.2.3/../../", "1.2.3\n", "01.2.3", "1.02.3", "2.4.0+build", "1.2.0000", "1.2"} {
		r.Version = bad
		if _, err := Sign(r, priv); err == nil {
			t.Fatalf("unsupported version %q", bad)
		}
	}
	r.Version = "1.2.3"
	r.Assets["linux-amd64"] = Asset{Size: MaxArchive + 1, Digest: strings.Repeat("0", 64)}
	if _, err := Sign(r, priv); err == nil {
		t.Fatal("archive over size limit")
	}
	delete(r.Assets, "linux-amd64")
	if _, err := Sign(r, priv); err == nil {
		t.Fatal("missing platform")
	}
}

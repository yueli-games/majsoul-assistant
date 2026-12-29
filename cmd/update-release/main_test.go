package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/yueli-games/majsoul-assistant/internal/updatefeed"
)

func TestLocalReleaseSigning(t *testing.T) {
	t.Chdir(t.TempDir())
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pub, priv := "updates.pub", "test.key"
	if e := generate(pub, priv); e != nil {
		t.Fatal(e)
	}
	if e := generate(pub, priv); e == nil {
		t.Fatal("overwrote an existing key")
	}
	if e := generate("second.pub", "other.key"); e != nil {
		t.Fatal(e)
	}
	if e := run([]string{"check", "-private", "other.key", "-public", pub}); e == nil {
		t.Fatal("mismatched signing key accepted")
	}
	var files []asset
	var sums strings.Builder
	for _, target := range updatefeed.Targets() {
		name := updatefeed.ArchiveName("1.2.3", target)
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(name)))
		files = append(files, asset{Name: name, Digest: "sha256:" + digest, State: "uploaded", Size: 213})
		fmt.Fprintf(&sums, "%s  %s\n", digest, name)
	}
	setState := func() {
		b, e := json.Marshal(map[string]any{"tag_name": "v1.2.3", "assets": files})
		if e != nil {
			t.Fatal(e)
		}
		write("state", string(b))
	}
	setState()
	write("sums", sums.String())
	write("notes", "## 这一版的变化\r\n\r\n- 可在线更新\r\n\r\n## 下载\r\n")
	params := []string{"-tag", "v1.2.3", "-public", pub, "-state", "state", "-notes", "notes", "-sums", "sums", "-index", "index"}
	sign := func() error { return run(append([]string{"sign", "-private", priv}, params...)) }
	verify := func() error { return run(append([]string{"verify"}, params...)) }
	if e := sign(); e != nil {
		t.Fatal(e)
	}
	if e := sign(); e == nil {
		t.Fatal("overwrote signed index")
	}
	if e := os.Rename(priv, "unused.key"); e != nil {
		t.Fatal(e)
	}
	if e := verify(); e != nil {
		t.Fatal("verification required the signing key", e)
	}
	files[0].Size++
	setState()
	if e := verify(); e == nil {
		t.Fatal("changed package size verified")
	}
	files[0].Size--
	setState()
	write("sums", "")
	if e := verify(); e == nil {
		t.Fatal("unverified assets accepted")
	}
	write("sums", sums.String())
	write("notes", "## 这一版的变化\n\n- 改动过的说明")
	if e := verify(); e == nil {
		t.Fatal("different notes verified")
	}
}

func TestTrustedPublisherKey(t *testing.T) {
	b, err := os.ReadFile("../../packaging/updates.pub")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = updatefeed.PublicKey(string(b)); err != nil {
		t.Fatal("invalid update public key")
	}
}

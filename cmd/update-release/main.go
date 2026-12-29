// Command update-release signs the release index on the publishing Mac.
// It reads only explicit file paths. It never makes network requests.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/yueli-games/majsoul-assistant/internal/updatefeed"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("用法 update-release keygen|check|sign|verify")
	}
	fs := flag.NewFlagSet("update-release", flag.ContinueOnError)
	pubFile := fs.String("public", "packaging/updates.pub", "Ed25519 public key file")
	keyFile := fs.String("private", "", "local signing key file")
	tag := fs.String("tag", "", "release tag")
	state := fs.String("state", "", "verified GitHub release metadata")
	notes := fs.String("notes", "", "release notes for the tag")
	sums := fs.String("sums", "", "verified SHA256SUMS.txt")
	file := fs.String("index", "", "signed update index")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("多余参数")
	}
	if args[0] == "keygen" {
		return generate(*pubFile, *keyFile)
	}
	p, err := os.ReadFile(*pubFile)
	if err != nil {
		return errors.New("未找到更新公钥")
	}
	pub, err := updatefeed.PublicKey(string(p))
	if err != nil {
		return errors.New("更新公钥格式不正确")
	}
	var key ed25519.PrivateKey
	if args[0] == "sign" || args[0] == "check" {
		key, err = loadKey(*keyFile, pub)
		if err != nil {
			return err
		}
		defer clear(key)
		if args[0] == "check" {
			return nil
		}
	} else if args[0] != "verify" {
		return errors.New("未知操作")
	}
	r, err := release(*tag, *state, *notes, *sums)
	if err != nil {
		return err
	}
	if args[0] == "sign" {
		data, err := updatefeed.Sign(r, key)
		if err != nil {
			return err
		}
		return writeNew(*file, data, 0600)
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		return errors.New("缺少更新清单")
	}
	signed, err := updatefeed.Verify(data, pub)
	if err != nil {
		return err
	}
	if signed.Version != r.Version || signed.Notes != r.Notes {
		return errors.New("清单与发布版本或说明不一致")
	}
	for target, a := range r.Assets {
		b := signed.Assets[target]
		if b.Size != a.Size || b.Digest != a.Digest {
			return errors.New("清单与上传附件不一致")
		}
	}
	return nil
}

func writeNew(path string, b []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

func generate(public, private string) error {
	if public == "" || private == "" || public == private {
		return errors.New("请指定两个不同的新文件")
	}
	for _, path := range []string{private, public} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return errors.New("目标文件已存在或无法访问，不覆盖")
		}
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	defer clear(key)
	if err := writeNew(private, []byte(base64.StdEncoding.EncodeToString(key)+"\n"), 0600); err != nil {
		return err
	}
	return writeNew(public, []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0644)
}

func loadKey(path string, pub ed25519.PublicKey) (ed25519.PrivateKey, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 256 {
		return nil, errors.New("请检查本机签名密钥的路径与权限（仅本人可读）")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(info, st) {
		return nil, errors.New("签名文件已更改")
	}
	b, err := io.ReadAll(io.LimitReader(f, 257))
	defer clear(b)
	if err != nil {
		return nil, err
	}
	raw := make([]byte, base64.StdEncoding.DecodedLen(len(b)))
	defer clear(raw)
	n, err := base64.StdEncoding.Strict().Decode(raw, bytes.TrimSpace(b))
	if err != nil || n != ed25519.PrivateKeySize {
		return nil, errors.New("更新签名密钥格式无效")
	}
	key := ed25519.NewKeyFromSeed(raw[:ed25519.SeedSize])
	if !key.Equal(ed25519.PrivateKey(raw[:n])) || !pub.Equal(key.Public()) {
		clear(key)
		return nil, errors.New("更新签名密钥与本版本的公钥不匹配")
	}
	return key, nil
}

type asset struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
	State  string `json:"state"`
}

func release(tag, stateFile, notesFile, sumsFile string) (updatefeed.Release, error) {
	var empty updatefeed.Release
	version := strings.TrimPrefix(tag, "v")
	if version == tag || !updatefeed.Stable(version) {
		return empty, errors.New("版本号无效")
	}
	state, err := os.ReadFile(stateFile)
	if err != nil {
		return empty, err
	}
	var gh struct {
		Tag    string  `json:"tag_name"`
		Pre    bool    `json:"prerelease"`
		Assets []asset `json:"assets"`
	}
	if json.Unmarshal(state, &gh) != nil || gh.Tag != tag || gh.Pre {
		return empty, errors.New("发布版本未核实")
	}
	notes, err := os.ReadFile(notesFile)
	if err != nil {
		return empty, err
	}
	_, changes, found := strings.Cut("\n"+strings.ReplaceAll(string(notes), "\r", ""), "\n## 这一版的变化\n")
	changes, _, _ = strings.Cut(changes, "\n## ")
	if !found || strings.TrimSpace(changes) == "" {
		return empty, errors.New("请在发布说明中写明这一版的变化")
	}
	sums, err := os.ReadFile(sumsFile)
	if err != nil {
		return empty, err
	}
	files := map[string]asset{}
	for _, a := range gh.Assets {
		if _, ok := files[a.Name]; ok {
			return empty, errors.New("发布中有同名附件")
		}
		files[a.Name] = a
	}
	r := updatefeed.Release{Version: version, Notes: strings.TrimSpace(changes), Assets: map[string]updatefeed.Asset{}}
	for _, target := range updatefeed.Targets() {
		name := updatefeed.ArchiveName(version, target)
		a := files[name]
		digest, ok := strings.CutPrefix(a.Digest, "sha256:")
		if !ok || len(digest) != 64 || a.State != "uploaded" || a.Size <= 0 || a.Size > updatefeed.MaxArchive ||
			!strings.Contains("\n"+string(sums), "\n"+digest+"  "+name+"\n") {
			return empty, fmt.Errorf("附件未通过核对 %s", name)
		}
		r.Assets[target] = updatefeed.Asset{Digest: digest, Size: a.Size}
	}
	return r, nil
}

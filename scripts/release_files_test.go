//go:build darwin || linux

package main

import (
	"os/exec"
	"testing"
)

// No Git, runner or GitHub access. Use disposable data on one filesystem,
// just like the packaging and publishing processes.
func TestVerificationNeverReplacesRelease(t *testing.T) {
	const script = `
source ./release-files.sh
root="$1"
key=v1.2.3-0123456789ab
zip=example.zip
sum=SHA256SUMS-macos.txt
archive="$(package_destination "$root" "$key" archive)"
if has_mac_artifacts "$archive" "$zip"; then exit 11; fi
mkdir "$root/input"
cd "$root/input"
printf 'original' > "$zip"
shasum -a 256 "$zip" > "$sum"
preserve_files "$archive" "$zip" "$sum"
has_mac_artifacts "$archive" "$zip"
verify_mac_pair "$archive" "$zip"
# Publishing may resume before or after the combined manifest exists.
cp "$sum" SHA256SUMS.txt
preserve_files "$archive" SHA256SUMS.txt
preserve_files "$archive" "$zip" "$sum" SHA256SUMS.txt
verify_mac_pair "$archive" "$zip"

first="$(package_destination "$root" "$key" check)"
second="$(package_destination "$root" "$key" check)"
test "$first" != "$second"
test "$first" != "$archive"
for dir in "$first" "$second"; do
  rm "$zip" "$sum"
  printf 'new bytes for %s' "$dir" > "$zip"
  shasum -a 256 "$zip" > "$sum"
  preserve_files "$dir" "$zip" "$sum"
  verify_mac_pair "$dir" "$zip"
  if preserve_files "$archive" "$zip" "$sum"; then exit 12; fi
done
rm SHA256SUMS.txt
printf 'wrong manifest' > SHA256SUMS.txt
if preserve_files "$archive" SHA256SUMS.txt; then exit 13; fi
test "$(cat "$archive/$zip")" = original
verify_mac_pair "$archive" "$zip"
# A partial draft, broken checksum or symlink must not trigger a rebuild.
rm "$second/$sum"
has_mac_artifacts "$second" "$zip"
if verify_mac_pair "$second" "$zip"; then exit 14; fi
printf 'invalid' > "$second/$sum"
if verify_mac_pair "$second" "$zip"; then exit 15; fi
rm "$second/$sum"
ln -s "$archive/$sum" "$second/$sum"
if preserve_files "$second" "$sum"; then exit 16; fi
if verify_mac_pair "$second" "$zip"; then exit 17; fi
verify_mac_pair "$archive" "$zip"
`
	cmd := exec.CommandContext(t.Context(), "bash", "-euo", "pipefail", "-c", script, "test", t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("archive preservation: %v\n%s", err, out)
	}
}

func TestUpdatePackages(t *testing.T) {
	const script = `
source ./release-files.sh
cd "$1"
mkdir -p "dist/雀魂助手.app/Contents/MacOS"
printf 'unrelated' > dist/notes
printf 'client' > dist/majsoul-assistant
chmod +x dist/majsoul-assistant
cp dist/majsoul-assistant dist/majsoul-assistant.exe
cp dist/majsoul-assistant dist/雀魂助手.app/Contents/MacOS/MajsoulAssistant
for item in majsoul-assistant majsoul-assistant.exe 雀魂助手.app; do
  pack_update dist "$item" "$item.tar.gz" "check-$item"
  test "$(ls -A "check-$item")" = "$item"
  diff -qr "dist/$item" "check-$item/$item"
  if pack_update dist "$item" "$item.tar.gz" another; then exit 11; fi
done
test -x check-majsoul-assistant/majsoul-assistant
test -x check-雀魂助手.app/雀魂助手.app/Contents/MacOS/MajsoulAssistant
ln -s ../../notes dist/雀魂助手.app/Contents/other
if pack_update dist 雀魂助手.app invalid.tar.gz invalid; then exit 12; fi
if pack_update dist notes unexpected.tar.gz unexpected; then exit 13; fi
zip=example-macos-arm64.zip
update=example-update-darwin-arm64.tar.gz
printf 'manual package' > "$zip"
cp 雀魂助手.app.tar.gz "$update"
shasum -a 256 "$zip" "$update" > SHA256SUMS-macos.txt
verify_mac_pair . "$zip" "$update"
printf 'changed' >> "$update"
if verify_mac_pair . "$zip" "$update"; then exit 14; fi
`
	cmd := exec.CommandContext(t.Context(), "bash", "-euo", "pipefail", "-c", script, "test", t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("update archive: %v\n%s", err, out)
	}
}

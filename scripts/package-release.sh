#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
tag="${1:?用法: scripts/package-release.sh vX.Y.Z}"
if [[ ! "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  printf '无效版本：%s（需要 vX.Y.Z）\n' "$tag" >&2
  exit 1
fi
if [[ "$(uname -s)" != Darwin ]]; then
  printf '%s\n' '请在 macOS 上运行，以验证 App 签名和保留应用包。' >&2
  exit 1
fi
root="$PWD"
prefix="majsoul-assistant-$tag"
out="$root/release"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
mkdir -p "$out" "$stage/windows" "$stage/linux" "$stage/macos"

MAJSOUL_LOCAL_ICON="$root/packaging/brand/ichihime.png" bash scripts/build.sh
app="$stage/macos/雀魂助手.app"
ditto 'dist/雀魂助手.app' "$app"
plutil -replace CFBundleShortVersionString -string "${tag#v}" "$app/Contents/Info.plist"
plutil -replace CFBundleVersion -string "${tag#v}" "$app/Contents/Info.plist"
codesign --force --sign - "$app"
codesign --verify --strict "$app"
test -s "$app/Contents/Resources/LocalIcon.icns"
cp dist/majsoul-assistant-windows-amd64.exe "$stage/windows/majsoul-assistant.exe"
install -m 755 dist/majsoul-assistant-linux-amd64 "$stage/linux/majsoul-assistant"
for platform in windows linux macos; do
  cp packaging/licenses/lz4.txt "$stage/$platform/"
  cp LICENSE README.md packaging/brand/NOTICE.md "$stage/$platform/"
  mkdir -p "$stage/$platform/packaging/brand" "$stage/$platform/docs/screenshots"
  cp packaging/brand/{ichihime.png,NOTICE.md} "$stage/$platform/packaging/brand/"
  cp docs/{tools.md,behavior.md} "$stage/$platform/docs/"
  cp docs/screenshots/{home-v03.jpg,fixed-v03.jpg} "$stage/$platform/docs/screenshots/"
done
ditto -c -k "$stage/macos" "$stage/$prefix-macos-arm64.zip"
ditto -c -k "$stage/windows" "$stage/$prefix-windows-amd64.zip"
COPYFILE_DISABLE=1 tar -czf "$stage/$prefix-linux-amd64.tar.gz" -C "$stage/linux" majsoul-assistant LICENSE README.md NOTICE.md lz4.txt packaging docs
(
  cd "$stage"
  shasum -a 256 "$prefix-macos-arm64.zip" "$prefix-windows-amd64.zip" "$prefix-linux-amd64.tar.gz" > SHA256SUMS.txt
  shasum -a 256 -c SHA256SUMS.txt
)
mkdir "$stage/check-mac" "$stage/check-win" "$stage/check-linux"
ditto -x -k "$stage/$prefix-macos-arm64.zip" "$stage/check-mac"
ditto -x -k "$stage/$prefix-windows-amd64.zip" "$stage/check-win"
tar -xzf "$stage/$prefix-linux-amd64.tar.gz" -C "$stage/check-linux"
codesign --verify --strict "$stage/check-mac/雀魂助手.app"
test "$(plutil -extract CFBundleShortVersionString raw "$stage/check-mac/雀魂助手.app/Contents/Info.plist")" = "${tag#v}"
test -x "$stage/check-linux/majsoul-assistant"
for platform in mac win linux; do
  test -s "$stage/check-$platform/packaging/brand/ichihime.png"
  test -s "$stage/check-$platform/packaging/brand/NOTICE.md"
  test -s "$stage/check-$platform/docs/tools.md"
  test -s "$stage/check-$platform/docs/behavior.md"
  test -s "$stage/check-$platform/docs/screenshots/home-v03.jpg"
  test -s "$stage/check-$platform/docs/screenshots/fixed-v03.jpg"
  cmp README.md "$stage/check-$platform/README.md"
  cmp packaging/licenses/lz4.txt "$stage/check-$platform/lz4.txt"
done
minimum="$(plutil -extract LSMinimumSystemVersion raw "$stage/check-mac/雀魂助手.app/Contents/Info.plist")"
minos="$(vtool -show-build "$stage/check-mac/雀魂助手.app/Contents/MacOS/MajsoulAssistant" | awk '$1 == "minos" { print $2 }')"
test "$minimum" = "$minos"
GOOS="$(go env GOHOSTOS)" GOARCH="$(go env GOHOSTARCH)" CGO_ENABLED=0 go run ./scripts/render-brand.go verify-windows "$stage/check-win/majsoul-assistant.exe"
for file in "$prefix-macos-arm64.zip" "$prefix-windows-amd64.zip" "$prefix-linux-amd64.tar.gz" SHA256SUMS.txt; do
  mv -f "$stage/$file" "$out/$file"
done

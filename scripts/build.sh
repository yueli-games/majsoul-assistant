#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
export CGO_ENABLED=0
mkdir -p dist
host_build=(env "GOOS=$(go env GOHOSTOS)" "GOARCH=$(go env GOHOSTARCH)")
"${host_build[@]}" go run ./scripts/render-brand.go
rsrc="cmd/majsoul-assistant/brand_windows_amd64.syso"
if ! (set -o noclobber; cat dist/brand_windows_amd64.syso > "$rsrc"); then
  printf '%s\n' "Windows resource path already exists: $rsrc" >&2
  exit 1
fi
local_brand=""
cleanup() {
  rm -f "$rsrc"
  if [ -n "$local_brand" ]; then rm -f "$local_brand"; fi
}
trap cleanup EXIT
if [ -n "${MAJSOUL_LOCAL_ICON:-}" ]; then
  candidate="internal/desktop/brand/local-build.png"
  if ! (set -o noclobber; cat dist/majsoul-assistant.png > "$candidate"); then
    printf '%s\n' "Local icon path already exists: $candidate" >&2
    exit 1
  fi
  local_brand="$candidate"
fi
GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o "dist/雀魂助手.app/Contents/MacOS/MajsoulAssistant" ./cmd/majsoul-assistant &
mac=$!
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H=windowsgui" -o dist/majsoul-assistant-windows-amd64.exe ./cmd/majsoul-assistant &
win=$!
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/majsoul-assistant-linux-amd64 ./cmd/majsoul-assistant &
lin=$!
wait "$mac"; wait "$win"; wait "$lin"
mac_contents="dist/雀魂助手.app/Contents"
cp packaging/licenses/lz4.txt "$mac_contents/Resources/lz4.txt"
if [ -n "$local_brand" ]; then
  mv -f "$mac_contents/Resources/MajsoulAssistant.icns" "$mac_contents/Resources/LocalIcon.icns"
  sed 's/MajsoulAssistant\.icns/LocalIcon.icns/; s@<string>2</string>@<string>3</string>@' packaging/macos/Info.plist > "$mac_contents/Info.plist"
else
  rm -f "$mac_contents/Resources/LocalIcon.icns"
  cp packaging/macos/Info.plist "$mac_contents/Info.plist"
fi
"${host_build[@]}" go run ./scripts/render-brand.go verify-windows dist/majsoul-assistant-windows-amd64.exe
# Seal the icon and plist together on macOS. This is local ad-hoc signing,
# not notarization or a Developer ID release.
if [ "$(uname -s)" = "Darwin" ]; then
  codesign --force --sign - "dist/雀魂助手.app"
  codesign --verify --strict "dist/雀魂助手.app"
fi

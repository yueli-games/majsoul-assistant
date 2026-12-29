#!/usr/bin/env bash
set -euo pipefail
scripts="$(cd -- "$(dirname -- "$0")" && pwd -P)"
target="${1:-all}"
case "$target" in
  macos|cloud|all) ;;
  *) echo "用法: scripts/build.sh [macos|cloud|all] [源码目录]" >&2; exit 1 ;;
esac
cd -- "${2:-$scripts/..}"
export CGO_ENABLED=0
mkdir -p dist
host_build=(env "GOOS=$(go env GOHOSTOS)" "GOARCH=$(go env GOHOSTARCH)")
"${host_build[@]}" go run "$scripts/render-brand.go" "$target"

# Our installers keep their existing names and application identifier.
# These are the same production flags MyGo sets for a signed-update build.
version="$(sed -n 's@.*<key>CFBundleShortVersionString</key><string>\([^<]*\)</string>.*@\1@p' packaging/macos/Info.plist)"
[[ "$version" =~ ^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$ ]] || { echo '应用版本无效' >&2; exit 1; }
if [ -n "${MAJSOUL_RELEASE_TAG:-}" ] && [ "$MAJSOUL_RELEASE_TAG" != "v$version" ]; then
  echo '标签与应用版本不符' >&2; exit 1
fi
flags="-s -w -X github.com/yueli-games/majsoul-assistant/internal/appupdate.version=$version"
if [ -f packaging/updates.pub ] && [ ! -L packaging/updates.pub ]; then
  pub="$(cat packaging/updates.pub)"
  [[ "$pub" =~ ^[a-zA-Z0-9+/]{43}=$ ]] || { echo '更新公钥格式不正确' >&2; exit 1; }
  flags+=" -X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageVersion=$version"
  flags+=" -X github.com/egoist/mygo.packageIdentifier=io.github.yuelioi.majsoul-assistant"
  flags+=" -X github.com/egoist/mygo.packageUpdateFeed=https://github.com/yueli-games/majsoul-assistant/releases/latest/download/majsoul-update.json"
  flags+=" -X github.com/egoist/mygo.packageUpdateKey=$pub"
  flags+=" -X github.com/yueli-games/majsoul-assistant/internal/appupdate.publicKey=$pub"
elif [ -n "${MAJSOUL_RELEASE_TAG:-}" ]; then
  echo '正式打包缺少更新公钥' >&2; exit 1
fi

generated=()
cleanup() {
  if [ "${#generated[@]}" -gt 0 ]; then rm -f -- "${generated[@]}"; fi
}
trap cleanup EXIT
add_resource() {
  if ! (set -o noclobber; cat "$1" > "$2"); then
    printf '无法写入资源，已有文件不会覆盖：%s\n' "$2" >&2
    exit 1
  fi
  generated+=("$2")
}
if [ -n "${MAJSOUL_LOCAL_ICON:-}" ]; then
  add_resource dist/majsoul-assistant.png internal/desktop/brand/local-build.png
fi

if [ "$target" != cloud ]; then
  app="dist/雀魂助手.app"
  GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="$flags" -o "$app/Contents/MacOS/MajsoulAssistant" ./cmd/majsoul-assistant
  cp packaging/licenses/lz4.txt "$app/Contents/Resources/lz4.txt"
  if [ -n "${MAJSOUL_LOCAL_ICON:-}" ]; then
    mv -f "$app/Contents/Resources/MajsoulAssistant.icns" "$app/Contents/Resources/LocalIcon.icns"
    sed 's/MajsoulAssistant\.icns/LocalIcon.icns/; s@<string>2</string>@<string>3</string>@' packaging/macos/Info.plist > "$app/Contents/Info.plist"
  else
    rm -f "$app/Contents/Resources/LocalIcon.icns"
    cp packaging/macos/Info.plist "$app/Contents/Info.plist"
  fi
  if [ "$(uname -s)" = Darwin ]; then
    codesign --force --sign - "$app"
    codesign --verify --strict "$app"
  fi
fi

if [ "$target" != macos ]; then
  add_resource dist/brand_windows_amd64.syso cmd/majsoul-assistant/brand_windows_amd64.syso
  GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$flags -H=windowsgui" -o dist/majsoul-assistant-windows-amd64.exe ./cmd/majsoul-assistant
  "${host_build[@]}" go run "$scripts/render-brand.go" verify-windows dist/majsoul-assistant-windows-amd64.exe
  GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$flags" -o dist/majsoul-assistant-linux-amd64 ./cmd/majsoul-assistant
fi

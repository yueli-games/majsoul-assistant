#!/usr/bin/env bash
set -euo pipefail
scripts="$(cd -- "$(dirname -- "$0")" && pwd -P)"
cd -- "$scripts/.."
root="$PWD"
source "$scripts/release-files.sh"
tag="${1:?用法: scripts/package-release.sh vX.Y.Z [macos [--archive]|cloud]}"
target="${2:-macos}"
purpose=archive
if [ "$target" = macos ] && [ "$#" -le 2 ]; then
  purpose=check
elif [ "$#" -gt 2 ] && ! [[ "$#" -eq 3 && "$target" = macos && "$3" = --archive ]]; then
  echo '参数错误，仅 Mac 正式归档使用 --archive。' >&2
  exit 1
fi
if [[ ! "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo "无效版本：${tag}（需要 vX.Y.Z）" >&2
  exit 1
fi
case "$target" in
  macos)
    [ "$(uname -s)" = Darwin ] && [ "$(uname -m)" = arm64 ] || { echo '请在 Apple 芯片 Mac 上打包。' >&2; exit 1; }
    platforms=(macos) ;;
  cloud) platforms=(windows linux) ;;
  *) echo '请选择 macos 或 cloud。' >&2; exit 1 ;;
esac
commit="$(git rev-parse --verify "refs/tags/$tag^{commit}")"
prefix="majsoul-assistant-$tag"
mkdir -p "$root/.task"
stage="$(mktemp -d "$root/.task/package.XXXXXXXX")"
trap 'rm -rf -- "$stage"' EXIT
# A detached, clean clone keeps local settings, ignored resources and sibling SDKs out.
git -c advice.detachedHead=false clone --quiet --no-local --depth=1 --branch "$tag" "$root" "$stage/source"
cd "$stage/source"
test "$(git rev-parse HEAD)" = "$commit"
export CGO_ENABLED=0 GOWORK=off GOFLAGS=-mod=readonly
go test -count=1 ./...
go vet ./...
go mod verify
if [ "$target" = macos ]; then
  CGO_ENABLED=1 go test -race -count=1 ./...
fi
MAJSOUL_RELEASE_TAG="$tag" MAJSOUL_LOCAL_ICON="$PWD/packaging/brand/ichihime.png" bash "$scripts/build.sh" "$target" "$PWD"
test -z "$(git status --porcelain)"

docs=(LICENSE README.md packaging/brand/{ichihime.png,NOTICE.md} docs/{tools.md,behavior.md} docs/screenshots/{home-v03.jpg,fixed-v03.jpg})
for platform in "${platforms[@]}"; do
  dest="$stage/$platform"
  mkdir -p "$dest/packaging/brand" "$dest/docs/screenshots"
  cp packaging/licenses/lz4.txt packaging/brand/NOTICE.md "$dest/"
  for file in "${docs[@]}"; do cp "$file" "$dest/$file"; done
  mkdir "$stage/check-$platform"
done

if [ "$target" = macos ]; then
  files=("$prefix-macos-arm64.zip" "$prefix-update-darwin-arm64.tar.gz")
  app="$stage/macos/雀魂助手.app"
  ditto dist/雀魂助手.app "$app"
  plutil -replace CFBundleShortVersionString -string "${tag#v}" "$app/Contents/Info.plist"
  plutil -replace CFBundleVersion -string "${tag#v}" "$app/Contents/Info.plist"
  codesign --force --sign - "$app"
  ditto -c -k "$stage/macos" "$stage/${files[0]}"
  ditto -x -k "$stage/${files[0]}" "$stage/check-macos"
  app="$stage/check-macos/雀魂助手.app"
  info="$app/Contents/Info.plist"
  binary="$app/Contents/MacOS/MajsoulAssistant"
  codesign --verify --strict "$app"
  test -s "$app/Contents/Resources/LocalIcon.icns"
  test "$(plutil -extract CFBundleIdentifier raw "$info")" = io.github.yuelioi.majsoul-assistant
  for key in CFBundleShortVersionString CFBundleVersion; do
    test "$(plutil -extract "$key" raw "$info")" = "${tag#v}"
  done
  test "$(plutil -extract LSMinimumSystemVersion raw "$info")" = "$(vtool -show-build "$binary" | awk '$1 == "minos" { print $2 }')"
  check_binary "$binary" darwin arm64
  mkdir "$stage/home"
  HOME="$stage/home" "$binary" --tools >/dev/null
  HOME="$stage/home" "$binary" --window-smoke
  pack_update "$stage/check-macos" 雀魂助手.app "$stage/${files[1]}" "$stage/update-darwin"
  codesign --verify --strict --deep "$stage/update-darwin/雀魂助手.app"
else
  files=("$prefix-windows-amd64.zip" "$prefix-linux-amd64.tar.gz" "$prefix-update-windows-amd64.tar.gz" "$prefix-update-linux-amd64.tar.gz")
  cp dist/majsoul-assistant-windows-amd64.exe "$stage/windows/majsoul-assistant.exe"
  install -m 755 dist/majsoul-assistant-linux-amd64 "$stage/linux/majsoul-assistant"
  (cd "$stage/windows" && zip -q -r "$stage/${files[0]}" .)
  COPYFILE_DISABLE=1 tar -czf "$stage/${files[1]}" -C "$stage/linux" majsoul-assistant LICENSE README.md NOTICE.md lz4.txt packaging docs
  unzip -q "$stage/${files[0]}" -d "$stage/check-windows"
  tar -xzf "$stage/${files[1]}" -C "$stage/check-linux"
  check_binary "$stage/check-windows/majsoul-assistant.exe" windows amd64
  go run "$scripts/render-brand.go" verify-windows "$stage/check-windows/majsoul-assistant.exe"
  test -x "$stage/check-linux/majsoul-assistant"
  check_binary "$stage/check-linux/majsoul-assistant" linux amd64
  pack_update "$stage/check-windows" majsoul-assistant.exe "$stage/${files[2]}" "$stage/update-windows"
  pack_update "$stage/check-linux" majsoul-assistant "$stage/${files[3]}" "$stage/update-linux"
  test -x "$stage/update-linux/majsoul-assistant"
  if [ "$(uname -s)" = Linux ]; then
    "$stage/check-linux/majsoul-assistant" --tools >/dev/null
  fi
fi
for platform in "${platforms[@]}"; do
  dest="$stage/check-$platform"
  cmp packaging/licenses/lz4.txt "$dest/lz4.txt"
  cmp packaging/brand/NOTICE.md "$dest/NOTICE.md"
  for file in "${docs[@]}"; do cmp "$file" "$dest/$file"; done
done
cd "$stage"
shasum -a 256 "${files[@]}" > "SHA256SUMS-$target.txt"
shasum -a 256 -c "SHA256SUMS-$target.txt"
out="$(package_destination "$root/release" "$tag-${commit:0:12}" "$purpose")"
preserve_files "$out" "${files[@]}" "SHA256SUMS-$target.txt"
printf '%s · %s · %s\n' "$commit" "$target" "$out"

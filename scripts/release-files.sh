#!/usr/bin/env bash
# Local archive operations only. Verification runs must be disposable.
package_destination() {
  local release="$1" key="$2" purpose="$3"
  [ ! -L "$release" ] || return 1
  case "$purpose" in
    check)
      [ ! -L "$release/verify" ] || return 1
      mkdir -p "$release/verify" || return 1
      mktemp -d "$release/verify/$key.XXXXXXXX" ;;
    archive)
      [ ! -L "$release/$key" ] || return 1
      mkdir -p "$release/$key" || return 1
      printf '%s\n' "$release/$key" ;;
    *) return 1 ;;
  esac
}

# Preflight every file before installing any. A hard link publishes a fully
# written file on the same volume without a check-then-overwrite race.
preserve_files() {
  local dest="$1" src name
  shift
  [ -d "$dest" ] && [ ! -L "$dest" ] || return 1
  for src in "$@"; do
    name="${src##*/}"
    [ -f "$src" ] && [ -s "$src" ] && [ ! -L "$src" ] || return 1
    if [ -e "$dest/$name" ] || [ -L "$dest/$name" ]; then
      if [ -L "$dest/$name" ] || [ ! -f "$dest/$name" ] || ! cmp -s "$src" "$dest/$name"; then
        printf '已保留原文件 %s，请核对来源和摘要。\n' "$name" >&2
        return 1
      fi
    fi
  done
  for src in "$@"; do
    name="${src##*/}"
    if [ ! -e "$dest/$name" ]; then
      ln "$src" "$dest/$name" || return 1
    fi
    [ ! -L "$dest/$name" ] && cmp -s "$src" "$dest/$name" || return 1
  done
}

# A partially saved package or a broken link also requires investigation.
has_mac_artifacts() {
  local name
  for name in "$2" "${2%-macos-arm64.zip}-update-darwin-arm64.tar.gz" SHA256SUMS-macos.txt SHA256SUMS.txt majsoul-update.json; do
    if [ -e "$1/$name" ] || [ -L "$1/$name" ]; then return 0; fi
  done
  return 1
}

verify_mac_pair() (
  local dir="$1" sums=SHA256SUMS-macos.txt name
  shift
  [ -d "$dir" ] && [ ! -L "$dir" ] || exit 1
  cd -- "$dir" || exit 1
  for name in "$@" "$sums"; do
    [ -f "$name" ] && [ -s "$name" ] && [ ! -L "$name" ] || exit 1
  done
  shasum -a 256 "$@" | cmp -s - "$sums" || exit 1
  if [ -e SHA256SUMS.txt ] || [ -L SHA256SUMS.txt ]; then
    [ -f SHA256SUMS.txt ] && [ ! -L SHA256SUMS.txt ] || exit 1
    head -n "$#" SHA256SUMS.txt | cmp -s - "$sums" || exit 1
  fi
)

# MyGo replaces only these entries. Never put readmes, unrelated files or
# a parent directory of the application in an automatic update.
pack_update() (
  set -euo pipefail
  local src="$1" name="$2" out="$3" check="$4" unexpected
  [ -d "$src" ] && [ ! -L "$src" ] && [ ! -L "$src/$name" ] || exit 1
  [ ! -e "$out" ] && [ ! -L "$out" ] || exit 1
  case "$name" in
    雀魂助手.app) [ -d "$src/$name" ] || exit 1 ;;
    majsoul-assistant|majsoul-assistant.exe) [ -f "$src/$name" ] || exit 1 ;;
    *) exit 1 ;;
  esac
  unexpected="$(find "$src/$name" ! -type f ! -type d -print -quit)" || exit 1
  [ -z "$unexpected" ] || exit 1
  COPYFILE_DISABLE=1 tar -czf "$out" -C "$src" "$name" || exit 1
  mkdir "$check" || exit 1
  tar -xzf "$out" -C "$check" || exit 1
  [ "$(ls -A "$check")" = "$name" ] || exit 1
  diff -qr "$src/$name" "$check/$name" || exit 1
)

check_binary() {
  local info
  info="$(go version -m "$1")" || return 1
  grep -Fq $'mod\tgithub.com/yueli-games/majsoul-assistant\t'"$tag"$'\t' <<<"$info" || return 1
  grep -Fqx $'\tbuild\t'"vcs.revision=$commit" <<<"$info" || return 1
  grep -Fqx $'\tbuild\tvcs.modified=false' <<<"$info" || return 1
  grep -Fqx $'\tbuild\t'"GOOS=$2" <<<"$info" || return 1
  grep -Fqx $'\tbuild\t'"GOARCH=$3" <<<"$info"
}

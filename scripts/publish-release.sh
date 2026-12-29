#!/usr/bin/env bash
# The Mac signs the verified package digests locally. The Windows and Linux
# binaries stay in Actions and Releases. No signing key goes to GitHub.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
source scripts/release-common.sh
source scripts/release-files.sh
usage() { fail '用法: scripts/publish-release.sh vX.Y.Z [--push-tag | --dispatch | --run 编号 | --verify 编号]'; }
mode="${2:-}"
case "$mode" in
  '') [ "$#" -eq 1 ] || usage ;;
  --push-tag|--dispatch) [ "$#" -eq 2 ] || usage ;;
  --run|--verify) [[ "$#" -eq 3 && "$3" =~ ^[0-9]+$ ]] || usage ;;
  *) usage ;;
esac
[ "$(uname -s)-$(uname -m)" = Darwin-arm64 ] || fail '请在 Apple 芯片 Mac 上运行。'
for tool in gh jq go git; do command -v "$tool" >/dev/null || fail "缺少 $tool"; done
init_release "$1"
signer="$stage/update-release"
private="${MAJSOUL_UPDATE_KEY:-$HOME/.secret/majsoul-assistant/update.key}"
if [ "$mode" != --verify ]; then
  # Fail even before creating a tag if we cannot authenticate this release.
  GOWORK=off go build -buildvcs=false -mod=readonly -o "$signer" ./cmd/update-release
  "$signer" check -private "$private"
fi
[ "$(gh api "repos/$repo" --jq .permissions.push)" = true ] || fail '请检查 gh 登录和仓库写权限。'
verify_only=false
draft=true
if [ "$mode" = --verify ]; then
  verify_only=true
  draft=false
fi
release_id="$(gh api --paginate "repos/$repo/releases?per_page=100" --jq ".[] | select(.tag_name == \"$tag\") | .id")"
if [ -n "$release_id" ]; then
  [[ "$release_id" =~ ^[0-9]+$ ]] || fail "发现多个 $tag 草稿，请先核对。"
  [ "$(gh api "repos/$repo/releases/$release_id" --jq .draft)" = "$draft" ] || fail '操作与发布状态不符，已公开版本不会被覆盖。'
elif [ "$verify_only" = true ]; then
  fail '没有可核验的公开版本。'
fi

if [ "$mode" = --push-tag ]; then
  [ "$(git branch --show-current)" = main ] && [ -z "$(git status --porcelain)" ] || fail '需要干净的 main 工作区。'
  [ "$(gh api "repos/$repo/commits/main" --jq .sha)" = "$(git rev-parse HEAD)" ] || fail '请先同步 main。'
  [ "$(plutil -extract CFBundleShortVersionString raw packaging/macos/Info.plist)" = "${tag#v}" ] || fail '应用版本和标签不一致。'
  grep -Fq "/blob/$tag/" docs/release-notes.md || fail '请先更新发布说明中的版本链接。'
  case "$(git remote get-url --push origin)" in
    "git@github.com:$repo.git"|"https://github.com/$repo.git") ;;
    *) fail '请核对 origin 的推送地址。' ;;
  esac
  remote_tag="$(git ls-remote --refs origin "refs/tags/$tag")"
  [ -z "$remote_tag" ] || fail "远端已有 ${tag}，请直接发布已有标签。"
  # A local go.work may point at changes the cloud builder cannot use.
  # Check the pinned SDK before the tag triggers any remote build.
  GOWORK=off CGO_ENABLED=0 go test -mod=readonly -count=1 ./... ||
    fail '独立构建检查失败。请核对 go.mod 中的 SDK 版本和测试结果，尚未创建标签。'
  [ -z "$(git status --porcelain)" ] || fail '检查后工作区有变化，尚未创建标签。'
  git tag -a "$tag" -m "雀魂助手 $tag"
  git push --no-follow-tags origin "refs/tags/$tag:refs/tags/$tag"
fi
resolve_source
mac_files=("$mac")
if [ "$online" = true ]; then
  mac_files+=("$mac_update")
  if [ "$verify_only" = true ]; then
    GOWORK=off go build -buildvcs=false -mod=readonly -o "$signer" ./cmd/update-release
  fi
fi
out="$PWD/release/$tag-${commit:0:12}"
case "$mode" in
  --dispatch)
    url="$(gh workflow run release.yml --ref main -f "tag=$tag")"
    echo "$url"
    run="${url##*/}" ;;
  --run|--verify) run="$3" ;;
  *) run="" ;;
esac

# Reuse a verified package even if publication stopped before creating a
# draft. Never rebuild a missing half of a pair or replace a published ZIP.
[ ! -L "$PWD/release" ] && [ ! -L "$out" ] || fail '发布目录为链接，请核对路径。'
if [ -z "$release_id" ] && ! has_mac_artifacts "$out" "$mac"; then
  bash scripts/package-release.sh "$tag" macos --archive
fi
verify_mac_pair "$out" "${mac_files[@]}" || fail '本机原包或校验文件缺失、摘要不符，请找回原文件后重试。'
mkdir "$stage/check-mac"
ditto -x -k "$out/$mac" "$stage/check-mac"
app="$stage/check-mac/雀魂助手.app"
codesign --verify --strict "$app"
check_binary "$app/Contents/MacOS/MajsoulAssistant" darwin arm64 || fail 'Mac 包的标签、提交或构建信息不匹配。'
mac_sha="$(awk 'NR==1 {print $1}' "$out/SHA256SUMS-macos.txt")"
if [ "$online" = true ]; then
  mac_update_sha="$(awk 'NR==2 {print $1}' "$out/SHA256SUMS-macos.txt")"
  mkdir "$stage/check-mac-update"
  tar -xzf "$out/$mac_update" -C "$stage/check-mac-update"
  [ "$(ls -A "$stage/check-mac-update")" = 雀魂助手.app ] || fail 'Mac 更新包目录不正确。'
  diff -qr "$app" "$stage/check-mac-update/雀魂助手.app"
  codesign --verify --strict --deep "$stage/check-mac-update/雀魂助手.app"
fi
if [ -z "$mode" ] || [ "$mode" = --push-tag ]; then
  run="$(gh run list --workflow release.yml --event push --commit "$commit" --json headBranch,databaseId --jq "map(select(.headBranch == \"$tag\"))[0].databaseId // empty")"
fi
check_build
echo "https://github.com/$repo/actions/runs/$run"
gh run watch "$run" --compact --interval 10 --exit-status
verify_tag
if [ -z "$release_id" ]; then
  # Use the existing tag. Do not ask GitHub to create a tag at a historical revision.
  release_id="$(gh api --method POST "repos/$repo/releases" -f "tag_name=$tag" \
    -f "name=雀魂助手 $tag" -F "body=@$stage/notes.md" -F draft=true --jq .id)"
fi
read_release "$draft"
if [ "$draft" = true ]; then
  for file in "${mac_files[@]}"; do
    if asset_hash "$file" >/dev/null; then
      [ "$(asset_hash "$file")" = "$(shasum -a 256 "$out/$file" | cut -d' ' -f1)" ] || fail '已有 Mac 附件摘要不同。'
    else
      if asset_hash "$index" >/dev/null; then fail '更新清单存在但 Mac 附件缺失。'; fi
      printf '本机上传 %s (%s bytes)\n' "$file" "$(stat -f %z "$out/$file")"
      gh release upload "$tag" "$out/$file"
      read_release true
    fi
  done
fi
require_mac

url="$(gh workflow run stage-release.yml --ref main -f "tag=$tag" -f "build_run=$run" \
  -f "release_id=$release_id" -f "mac_sha=$mac_sha" -f "mac_update_sha=$mac_update_sha" -f "verify_only=$verify_only")"
echo "$url"
stage_run="${url##*/}"
[[ "$stage_run" =~ ^[0-9]+$ ]] || fail '无法确认云端附件任务编号。'
gh run watch "$stage_run" --compact --interval 10 --exit-status

# Reconstruct the manifest from small API responses without fetching the packages.
read_release "$draft"
require_mac
win_sha="$(asset_hash "$win")"
linux_sha="$(asset_hash "$linux")"
cloud_digests=("$win_sha" "$linux_sha")
if [ "$online" = true ]; then
  win_update_sha="$(asset_hash "$win_update")"
  linux_update_sha="$(asset_hash "$linux_update")"
  cloud_digests+=("$win_update_sha" "$linux_update_sha")
fi
(cd "$stage" && write_manifest "${cloud_digests[@]}")
compare_packages
verify_tag
if [ "$online" = true ]; then
  params=(-tag "$tag" -public "$stage/updates.pub" -state "$stage/state.json" -notes "$stage/notes.md" -sums "$stage/$sums" -index "$stage/$index")
  if asset_hash "$index" >/dev/null; then
    gh release download "$tag" --pattern "$index" --dir "$stage"
  elif [ "$draft" = true ]; then
    "$signer" sign "${params[@]}" -private "$private"
  else
    fail '发布页缺少签名更新清单。'
  fi
  "$signer" verify "${params[@]}"
  if [ "$draft" = true ]; then
    preserve_files "$out" "$stage/$index" || fail '本机已有不同的更新清单。'
    if ! asset_hash "$index" >/dev/null; then
      gh release upload "$tag" "$stage/$index"
      read_release true
    fi
  fi
  (cd "$stage"; shasum -a 256 "$index" >> expected; LC_ALL=C sort -o expected expected)
  cmp "$stage/expected" "$stage/remote"
fi
if [ "$draft" = true ]; then
  preserve_files "$out" "$stage/$sums" || fail '本机已有不同的校验清单，未公开草稿。'
  gh api --method PATCH "repos/$repo/releases/$release_id" -F draft=false -f make_latest=true --silent
  read_release false
  cmp "$stage/expected" "$stage/remote"
  [ "$(gh api "repos/$repo/releases/latest" --jq .id)" = "$release_id" ] || fail '版本已公开，最新版链接尚未指向该版本，请核对发布页。'
fi
jq -r .html_url "$stage/state.json"

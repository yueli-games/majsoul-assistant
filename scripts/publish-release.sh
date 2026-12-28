#!/usr/bin/env bash
# This Mac sends its ZIP only. No cloud artifacts are downloaded here.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
source scripts/release-common.sh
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
  git tag -a "$tag" -m "雀魂助手 $tag"
  git push --no-follow-tags origin "refs/tags/$tag:refs/tags/$tag"
fi
resolve_source
out="$PWD/release/$tag-${commit:0:12}"
case "$mode" in
  --dispatch)
    url="$(gh workflow run release.yml --ref main -f "tag=$tag")"
    echo "$url"
    run="${url##*/}" ;;
  --run|--verify) run="$3" ;;
  *) run="" ;;
esac

# A retry reuses the local ZIP, preserving its verified digest.
if [ -n "$release_id" ]; then
  [ -f "$out/$mac" ] && [ -f "$out/SHA256SUMS-macos.txt" ] || fail '请先找回对应版本的本机包和校验文件。'
else
  bash scripts/package-release.sh "$tag" macos
fi
(cd "$out" && shasum -a 256 "$mac" | cmp - SHA256SUMS-macos.txt)
mac_sha="$(cut -d' ' -f1 "$out/SHA256SUMS-macos.txt")"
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
if [ "$draft" = true ] && ! asset_hash "$mac" >/dev/null; then
  printf '本机上传 %s (%s bytes)\n' "$mac" "$(stat -f %z "$out/$mac")"
  gh release upload "$tag" "$out/$mac"
  read_release true
fi
require_mac

url="$(gh workflow run stage-release.yml --ref main -f "tag=$tag" -f "build_run=$run" \
  -f "release_id=$release_id" -f "mac_sha=$mac_sha" -f "verify_only=$verify_only")"
echo "$url"
stage_run="${url##*/}"
[[ "$stage_run" =~ ^[0-9]+$ ]] || fail '无法确认云端附件任务编号。'
gh run watch "$stage_run" --compact --interval 10 --exit-status

# Reconstruct the manifest from small API responses without fetching the packages.
read_release "$draft"
require_mac
win_sha="$(asset_hash "$win")"
linux_sha="$(asset_hash "$linux")"
(cd "$stage" && write_manifest "$win_sha" "$linux_sha")
cmp "$stage/expected" "$stage/remote"
verify_tag
if [ "$draft" = true ]; then
  cp "$stage/$sums" "$out/$sums"
  gh api --method PATCH "repos/$repo/releases/$release_id" -F draft=false -f make_latest=true --silent
  read_release false
  cmp "$stage/expected" "$stage/remote"
  [ "$(gh api "repos/$repo/releases/latest" --jq .id)" = "$release_id" ] || fail '版本已公开，最新版链接尚未指向该版本，请核对发布页。'
fi
jq -r .html_url "$stage/state.json"

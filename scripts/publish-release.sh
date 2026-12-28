#!/usr/bin/env bash
# The publisher runs on an Apple Silicon Mac. Only this process can publish.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
repo=yueli-games/majsoul-assistant
export GH_REPO="github.com/$repo" GH_HOST=github.com GH_PROMPT_DISABLED=1
fail() { echo "$*" >&2; exit 1; }
usage() { fail '用法: scripts/publish-release.sh vX.Y.Z [--push-tag | --dispatch | --run 任务编号]'; }
tag="${1:-}"
mode="${2:-}"
[[ "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || usage
case "$mode" in
  '') [ "$#" -eq 1 ] || usage ;;
  --push-tag|--dispatch) [ "$#" -eq 2 ] || usage ;;
  --run) [[ "$#" -eq 3 && "$3" =~ ^[0-9]+$ ]] || usage ;;
  *) usage ;;
esac
[ "$(uname -s)-$(uname -m)" = Darwin-arm64 ] || fail '请在 Apple 芯片 Mac 上运行。'
for tool in gh jq go git; do command -v "$tool" >/dev/null || fail "缺少 $tool"; done
[ "$(gh api "repos/$repo" --jq .permissions.push)" = true ] || fail '请检查 gh 登录和仓库写权限。'

find_release() {
  gh api --paginate "repos/$repo/releases?per_page=100" --jq ".[] | select(.tag_name == \"$tag\") | .id"
}
release_id="$(find_release)"
if [ -n "$release_id" ]; then
  [[ "$release_id" =~ ^[0-9]+$ ]] || fail "发现多个 $tag 草稿，请先核对。"
  [ "$(gh api "repos/$repo/releases/$release_id" --jq .draft)" = true ] || fail "$tag 已经公开，不覆盖。"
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

commit="$(git rev-parse --verify "refs/tags/$tag^{commit}")"
verify_tag() {
  local object
  object="$(gh api "repos/$repo/git/ref/tags/$tag" --jq .object.sha)"
  [ "$object" = "$(git rev-parse "refs/tags/$tag")" ] && [ "$commit" = "$(git rev-parse "refs/tags/$tag^{commit}")" ] || fail '本地与远端标签不一致。'
}
verify_tag
out="$PWD/release/$tag-${commit:0:12}"
prefix="majsoul-assistant-$tag"
mac="$prefix-macos-arm64.zip"
win="$prefix-windows-amd64.zip"
linux="$prefix-linux-amd64.tar.gz"
mkdir -p .task
stage="$(mktemp -d "$PWD/.task/publish.XXXXXXXX")"
trap 'rm -rf -- "$stage"' EXIT
git show "$commit:docs/release-notes.md" > "$stage/notes.md"
test -s "$stage/notes.md"

case "$mode" in
  --dispatch)
    url="$(gh workflow run release.yml --ref main -f "tag=$tag")"
    echo "$url"
    run="${url##*/}" ;;
  --run) run="$3" ;;
  *) run="" ;;
esac

# A retry reuses the verified local ZIP so its timestamp and digest stay stable.
if [ -n "$release_id" ]; then
  [ -f "$out/$mac" ] && [ -f "$out/SHA256SUMS-macos.txt" ] || fail '已有草稿，请先找回对应的本机包和校验文件。'
else
  bash scripts/package-release.sh "$tag" macos
fi
(cd "$out" && shasum -a 256 "$mac" | cmp - SHA256SUMS-macos.txt)
if [ -z "$mode" ] || [ "$mode" = --push-tag ]; then
  run="$(gh run list --workflow release.yml --event push --commit "$commit" --json headBranch,databaseId --jq "map(select(.headBranch == \"$tag\"))[0].databaseId // empty")"
fi
[[ "$run" =~ ^[0-9]+$ ]] || fail '未找到标签任务。已有任务请指定 --run 编号，需重新打包时使用 --dispatch。'
echo "https://github.com/$repo/actions/runs/$run"
gh api "repos/$repo/actions/runs/$run" | jq -e --arg tag "$tag" --arg commit "$commit" --arg repo "$repo" '
  .path == ".github/workflows/release.yml" and .head_repository.full_name == $repo and
  ((.event == "push" and .head_sha == $commit and .head_branch == $tag) or
   (.event == "workflow_dispatch" and .head_branch == "main"))' >/dev/null || fail '云端任务和版本不匹配。'
gh run watch "$run" --compact --interval 10 --exit-status
gh run download "$run" --name "cloud-$tag-$commit" --dir "$stage/cloud"
(
  cd "$stage/cloud"
  shasum -a 256 "$win" "$linux" | cmp - SHA256SUMS-cloud.txt
  cp "$win" "$linux" SHA256SUMS-cloud.txt "$out/"
)
cd "$out"
files=("$mac" "$win" "$linux" SHA256SUMS.txt)
cat SHA256SUMS-macos.txt SHA256SUMS-cloud.txt > SHA256SUMS.txt
shasum -a 256 -c SHA256SUMS.txt
shasum -a 256 "${files[@]}" | LC_ALL=C sort > "$stage/expected"
verify_tag
if [ -z "$release_id" ]; then
  # The existing tag selects the source. Never request creation of a new tag
  # from a historical workflow revision via target_commitish.
  release_id="$(gh api --method POST "repos/$repo/releases" -f "tag_name=$tag" \
    -f "name=雀魂助手 $tag" -F "body=@$stage/notes.md" -F draft=true --jq .id)"
  [[ "$release_id" =~ ^[0-9]+$ ]] || fail '无法唯一确认发布草稿。'
fi

# Never clobber assets. A partial upload may resume only with identical bytes.
check_release() {
  gh api "repos/$repo/releases/$release_id" > "$stage/state.json"
  jq -e --arg tag "$tag" --argjson draft "$1" --rawfile notes "$stage/notes.md" '
    .tag_name == $tag and .draft == $draft and
    .prerelease == false and .name == ("雀魂助手 " + $tag) and
    ((.body | gsub("\\r";"") | rtrimstr("\n")) == ($notes | rtrimstr("\n"))) and
    all(.assets[]; .state == "uploaded" and .size > 0 and (.digest | test("^sha256:[0-9a-f]{64}$")))' "$stage/state.json" >/dev/null || fail '发布状态、说明或附件异常，已停止。'
  jq -r '.assets[] | (.digest[7:] + "  " + .name)' "$stage/state.json" | LC_ALL=C sort > "$stage/remote"
  LC_ALL=C comm -23 "$stage/remote" "$stage/expected" > "$stage/unexpected"
  [ ! -s "$stage/unexpected" ] || fail '已上传的文件与本次产物不同，不覆盖。'
}
check_release true
missing=()
for file in "${files[@]}"; do
  if ! jq -e --arg name "$file" 'any(.assets[]; .name == $name)' "$stage/state.json" >/dev/null; then
    missing+=("$file")
  fi
done
if [ "${#missing[@]}" -gt 0 ]; then
  printf '上传到草稿：%s\n' "${missing[@]}"
  gh release upload "$tag" "${missing[@]}"
fi
check_release true
cmp "$stage/expected" "$stage/remote"
verify_tag
gh api --method PATCH "repos/$repo/releases/$release_id" -F draft=false -f make_latest=true --silent
check_release false
cmp "$stage/expected" "$stage/remote"
jq -r .html_url "$stage/state.json"
[ "$(gh api "repos/$repo/releases/latest" --jq .id)" = "$release_id" ] || fail '版本已公开，最新版链接尚未指向该版本，请核对发布页。'

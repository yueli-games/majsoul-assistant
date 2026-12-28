#!/usr/bin/env bash
# Shared by the local Mac publisher and the cloud package uploader.
repo=yueli-games/majsoul-assistant
export GH_REPO="github.com/$repo" GH_HOST=github.com GH_PROMPT_DISABLED=1

fail() { echo "$*" >&2; exit 1; }

init_release() {
  root="$PWD"
  run=""
  release_id=""
  mac_sha=""
  tag="$1"
  [[ "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || fail '版本格式应为 vX.Y.Z。'
  prefix="majsoul-assistant-$tag"
  mac="$prefix-macos-arm64.zip"
  win="$prefix-windows-amd64.zip"
  linux="$prefix-linux-amd64.tar.gz"
  sums=SHA256SUMS.txt
  mkdir -p .task
  stage="$(mktemp -d "$PWD/.task/publish.XXXXXXXX")"
  trap 'rm -rf -- "$stage"' EXIT
}

resolve_source() {
  commit="$(git rev-parse --verify "refs/tags/$tag^{commit}")"
  verify_tag
  git show "$commit:docs/release-notes.md" > "$stage/notes.md"
  test -s "$stage/notes.md"
}

verify_tag() {
  local object
  object="$(gh api "repos/$repo/git/ref/tags/$tag" --jq .object.sha)"
  [ "$object" = "$(git -C "$root" rev-parse "refs/tags/$tag")" ] && [ "$commit" = "$(git -C "$root" rev-parse "refs/tags/$tag^{commit}")" ] || fail '本地与远端标签不一致。'
}

check_build() {
  [[ "$run" =~ ^[0-9]+$ ]] || fail '未找到云端任务。已有任务请指定 --run 编号，需重新打包时使用 --dispatch。'
  gh api "repos/$repo/actions/runs/$run" | jq -e --arg tag "$tag" --arg commit "$commit" --arg repo "$repo" '
    .path == ".github/workflows/release.yml" and .head_repository.full_name == $repo and
    ((.event == "push" and .head_sha == $commit and .head_branch == $tag) or
     (.event == "workflow_dispatch" and .head_branch == "main"))' >/dev/null || fail '云端任务和版本不匹配。'
}

# Only these four names may be present. Existing files are never overwritten.
read_release() {
  local state="$stage/state.json"
  [[ "$release_id" =~ ^[0-9]+$ ]] || fail '无法唯一确认发布草稿。'
  gh api "repos/$repo/releases/$release_id" > "$state"
  jq -e --arg tag "$tag" --argjson draft "$1" --rawfile notes "$stage/notes.md" \
    --arg mac "$mac" --arg win "$win" --arg linux "$linux" --arg sums "$sums" '
    .tag_name == $tag and .draft == $draft and .prerelease == false and
    .name == ("雀魂助手 " + $tag) and
    ((.body | gsub("\\r";"") | rtrimstr("\n")) == ($notes | rtrimstr("\n"))) and
    (([.assets[].name] | unique | length) == (.assets | length)) and
    all(.assets[]; .state == "uploaded" and .size > 0 and
      (.name as $n | [$mac,$win,$linux,$sums] | index($n) != null) and
      (.digest | test("^sha256:[0-9a-f]{64}$")))' "$state" >/dev/null || fail '发布状态、说明或附件异常，已停止。'
  jq -r '.assets[] | (.digest[7:] + "  " + .name)' "$state" | LC_ALL=C sort > "$stage/remote"
}

asset_hash() {
  jq -er --arg name "$1" '.assets[] | select(.name == $name) | .digest[7:]' "$stage/state.json"
}

require_mac() {
  [ "$(asset_hash "$mac")" = "$mac_sha" ] || fail 'Mac 包不存在或摘要不一致，已停止。'
}

# Both hosts compute the same manifest in a fixed order, using their own inputs.
write_manifest() {
  printf '%s  %s\n' "$mac_sha" "$mac" "$1" "$win" "$2" "$linux" > "$sums"
  { cat "$sums"; shasum -a 256 "$sums"; } | LC_ALL=C sort > "$stage/expected"
}

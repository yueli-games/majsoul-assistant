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
  mac_update="$prefix-update-darwin-arm64.tar.gz"
  win_update="$prefix-update-windows-amd64.tar.gz"
  linux_update="$prefix-update-linux-amd64.tar.gz"
  index=majsoul-update.json
  online=true
  mac_update_sha=""
  sums=SHA256SUMS.txt
  mkdir -p .task
  stage="$(mktemp -d "$PWD/.task/publish.XXXXXXXX")"
  trap 'rm -rf -- "$stage"' EXIT
}

resolve_source() {
  local tagged_key
  commit="$(git rev-parse --verify "refs/tags/$tag^{commit}")"
  verify_tag
  git show "$commit:docs/release-notes.md" > "$stage/notes.md"
  test -s "$stage/notes.md"
  # Keep the existing read-only check of the original four-file release.
  # A new draft always needs a signed index, regardless of its tag.
  tagged_key="$(git ls-tree --name-only "$commit" -- packaging/updates.pub)"
  if [ "$draft" = false ] && [ "$tag" = v0.3.0 ] && [ -z "$tagged_key" ]; then
    online=false
  else
    git show "$commit:packaging/updates.pub" > "$stage/updates.pub"
    test -s "$stage/updates.pub"
    cmp "$stage/updates.pub" "$root/packaging/updates.pub" || fail '更新公钥与标签不一致。'
  fi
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

# Only the exact names for this tag may be present. Never accept an
# arbitrary uploaded file as an archive to sign.
read_release() {
  local state="$stage/state.json"
  [[ "$release_id" =~ ^[0-9]+$ ]] || fail '无法唯一确认发布草稿。'
  gh api "repos/$repo/releases/$release_id" > "$state"
  jq -e --arg tag "$tag" --argjson draft "$1" --rawfile notes "$stage/notes.md" \
    --argjson online "$online" --arg mu "$mac_update" --arg wu "$win_update" --arg lu "$linux_update" --arg idx "$index" \
    --arg mac "$mac" --arg win "$win" --arg linux "$linux" --arg sums "$sums" '
    .tag_name == $tag and .draft == $draft and .prerelease == false and
    .name == ("雀魂助手 " + $tag) and
    ((.body | gsub("\\r";"") | rtrimstr("\n")) == ($notes | rtrimstr("\n"))) and
    (([.assets[].name] | unique | length) == (.assets | length)) and
    all(.assets[]; .state == "uploaded" and .size > 0 and
      (.name as $n | ([$mac,$win,$linux,$sums] + (if $online then [$mu,$wu,$lu,$idx] else [] end)) | index($n) != null) and
      (.name != $idx or .size <= 65536) and
      (.digest | test("^sha256:[0-9a-f]{64}$")))' "$state" >/dev/null || fail '发布状态、说明或附件异常，已停止。'
  jq -r '.assets[] | (.digest[7:] + "  " + .name)' "$state" | LC_ALL=C sort > "$stage/remote"
}

asset_hash() {
  jq -er --arg name "$1" '.assets[] | select(.name == $name) | .digest[7:]' "$stage/state.json"
}

require_mac() {
  [ "$(asset_hash "$mac")" = "$mac_sha" ] || fail 'Mac 包不存在或摘要不一致，已停止。'
  if [ "$online" = true ]; then
    [ "$(asset_hash "$mac_update")" = "$mac_update_sha" ] || fail 'Mac 更新包不存在或摘要不一致，已停止。'
  fi
}

# Both hosts compute the same manifest in a fixed order, using their own inputs.
write_manifest() {
  {
    printf '%s  %s\n' "$mac_sha" "$mac"
    if [ "$online" = true ]; then printf '%s  %s\n' "$mac_update_sha" "$mac_update"; fi
    printf '%s  %s\n' "$1" "$win" "$2" "$linux"
    if [ "$online" = true ]; then printf '%s  %s\n' "$3" "$win_update" "$4" "$linux_update"; fi
  } > "$sums"
  { cat "$sums"; shasum -a 256 "$sums"; } | LC_ALL=C sort > "$stage/expected"
}

# The publishing Mac authenticates this separate file after both package
# sets have been verified. The runner must neither sign nor replace it.
compare_packages() {
  awk -v idx="$index" '$2 != idx' "$stage/remote" | cmp "$stage/expected" -
}

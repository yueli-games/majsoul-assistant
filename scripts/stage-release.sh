#!/usr/bin/env bash
# Run only in the main branch workflow. The Mac archive never passes through here.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
source scripts/release-common.sh
[ "${GITHUB_ACTIONS:-}" = true ] && [ "${RUNNER_OS:-}" = Linux ] &&
  [ "${GITHUB_REPOSITORY:-}" = "$repo" ] && [ "${GITHUB_REF:-}" = refs/heads/main ] ||
  fail '仅允许在本仓库的 main 云端工作流执行。'
case "${1:-}" in
  verify) draft=false ;;
  upload) draft=true ;;
  *) fail '请选择 verify 或 upload。' ;;
esac
init_release "$TAG"
run="${BUILD_RUN:?缺少构建编号}"
release_id="${RELEASE_ID:?缺少发布编号}"
mac_sha="${MAC_SHA:?缺少 Mac 摘要}"
[[ "$mac_sha" =~ ^[0-9a-f]{64}$ ]] || fail 'Mac 摘要无效。'
resolve_source
git merge-base --is-ancestor "$commit" HEAD
check_build
[ "$(gh api "repos/$repo/actions/runs/$run" --jq .conclusion)" = success ] || fail '构建任务尚未成功。'
read_release "$draft"
require_mac

gh run download "$run" --name "cloud-$tag-$commit" --dir "$stage/cloud"
cd "$stage/cloud"
for file in "$win" "$linux" SHA256SUMS-cloud.txt; do
  [ -s "$file" ] && [ -f "$file" ] && [ ! -L "$file" ] || fail "云端产物无效：$file"
done
shasum -a 256 "$win" "$linux" | cmp - SHA256SUMS-cloud.txt
write_manifest "$(awk 'NR==1 {print $1}' SHA256SUMS-cloud.txt)" "$(awk 'NR==2 {print $1}' SHA256SUMS-cloud.txt)"

if [ "$draft" = true ]; then
  LC_ALL=C comm -23 "$stage/remote" "$stage/expected" > "$stage/unexpected"
  [ ! -s "$stage/unexpected" ] || fail '已有附件与本次构建不同，不覆盖。'
  missing=()
  for file in "$win" "$linux" "$sums"; do
    if ! asset_hash "$file" >/dev/null; then missing+=("$file"); fi
  done
  if [ "${#missing[@]}" -gt 0 ]; then
    verify_tag
    printf '云端上传 %s\n' "${missing[@]}"
    gh release upload "$tag" "${missing[@]}"
  fi
  read_release true
fi
cmp "$stage/expected" "$stage/remote"
echo "已核对 $tag 的三个安装包和校验文件。"

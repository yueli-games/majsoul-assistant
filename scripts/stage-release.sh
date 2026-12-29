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
cloud_files=("$win" "$linux")
if [ "$online" = true ]; then
  mac_update_sha="${MAC_UPDATE_SHA:-}"
  [[ "$mac_update_sha" =~ ^[0-9a-f]{64}$ ]] || fail 'Mac 更新包摘要无效。'
  cloud_files+=("$win_update" "$linux_update")
fi
git merge-base --is-ancestor "$commit" HEAD
check_build
[ "$(gh api "repos/$repo/actions/runs/$run" --jq .conclusion)" = success ] || fail '构建任务尚未成功。'
read_release "$draft"
require_mac

gh run download "$run" --name "cloud-$tag-$commit" --dir "$stage/cloud"
cd "$stage/cloud"
for file in "${cloud_files[@]}" SHA256SUMS-cloud.txt; do
  [ -s "$file" ] && [ -f "$file" ] && [ ! -L "$file" ] || fail "云端产物无效：$file"
done
shasum -a 256 "${cloud_files[@]}" | cmp - SHA256SUMS-cloud.txt
digests=()
while read -r hash _; do digests+=("$hash"); done < SHA256SUMS-cloud.txt
write_manifest "${digests[@]}"

if [ "$draft" = true ]; then
  if asset_hash "$index" >/dev/null; then
    compare_packages || fail '已经生成更新清单，附件不完整，停止续传。'
  fi
  awk -v idx="$index" '$2 != idx' "$stage/remote" | LC_ALL=C comm -23 - "$stage/expected" > "$stage/unexpected"
  [ ! -s "$stage/unexpected" ] || fail '已有附件与本次构建不同，不覆盖。'
  missing=()
  for file in "${cloud_files[@]}" "$sums"; do
    if ! asset_hash "$file" >/dev/null; then missing+=("$file"); fi
  done
  if [ "${#missing[@]}" -gt 0 ]; then
    verify_tag
    printf '云端上传 %s\n' "${missing[@]}"
    gh release upload "$tag" "${missing[@]}"
  fi
  read_release true
fi
compare_packages
echo "已核对 $tag 的三端包和校验文件。"

#!/usr/bin/env bash
# 从上游只读包创建可编辑工作副本 src/artex。
# 用法: scripts/bootstrap-src.sh [--force]
#   --force  删除现有 src/artex 后重建（只影响 src/artex）
set -euo pipefail
source "$(dirname "$0")/lib.sh"

FORCE=0
for arg in "$@"; do
  case "$arg" in
    --force) FORCE=1 ;;
    -h|--help) sed -n '2,5p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "未知参数: $arg（--help 查看用法）" ;;
  esac
done

[ -f "$PKG/source/go.mod" ] || die "上游源码缺失: $PKG/source"
if [ -d "$SRC" ]; then
  if [ "$FORCE" -eq 0 ]; then
    log "工作副本已存在，跳过: $SRC（--force 可重建）"
    exit 0
  fi
  case "$SRC" in
    "$ROOT"/src/artex) rm -rf "$SRC" ;;
    *) die "拒绝删除非默认路径: $SRC" ;;
  esac
fi
mkdir -p "$(dirname "$SRC")"
cp -a "$PKG/source" "$SRC"
log "已创建工作副本: $SRC"

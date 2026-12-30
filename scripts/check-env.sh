#!/usr/bin/env bash
# 检查构建/运行 ARTEX 所需的本机环境、上游资产与工作副本。
# 用法: scripts/check-env.sh [--soft]
# 退出码: 0 = 必需项齐全; 1 = 有必需项缺失（--soft 时恒为 0，仅提示）。
set -euo pipefail
source "$(dirname "$0")/lib.sh"

SOFT=0
for arg in "$@"; do
  case "$arg" in
    --soft) SOFT=1 ;;
    -h|--help)
      sed -n '2,4p' "$0" | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *) die "未知参数: $arg（--help 查看用法）" ;;
  esac
done

missing=0
ok()  { printf '  ok    %-18s %s\n' "$1" "$2"; }
bad() { printf '  MISS  %-18s %s\n' "$1" "$2"; missing=1; }
opt() { printf '  info  %-18s %s\n' "$1" "$2"; }

echo "== 必需工具链 =="
if have go; then ok go "$(go version)"; else bad go "未安装；apt 安装 golang-go(1.27) 或官方 tarball（见 docs/03-runbook.md）"; fi
if have node; then ok node "$(node -v)"; else opt node "未安装（只影响 --frontend 构建）"; fi
if have pnpm; then opt pnpm "$(pnpm -v)"; elif have npm; then opt npm "$(npm -v)"; else opt npm "未安装（只影响 --frontend 构建）"; fi
if have psql; then ok psql "$(psql --version)"; else bad psql "未安装（PostgreSQL 客户端）"; fi
if have python3; then ok python3 "$(python3 --version 2>&1)"; else bad python3 "未安装"; fi
if have curl; then ok curl "$(curl --version | head -1)"; else bad curl "未安装"; fi
if have make; then ok make "$(make --version | head -1)"; else opt make "未安装"; fi
if have git; then ok git "$(git --version)"; else opt git "未安装"; fi

echo
echo "== PostgreSQL 服务 =="
PGHOST="127.0.0.1"; PGPORT="5432"
if [ -n "${ARTEX_PG_DSN:-}" ]; then
  read -r PGHOST PGPORT <<< "$(python3 -c 'import sys, urllib.parse as u; p = u.urlparse(sys.argv[1]); print(p.hostname or "127.0.0.1", p.port or 5432)' "$ARTEX_PG_DSN" 2>/dev/null || echo "127.0.0.1 5432")"
fi
if have pg_isready && pg_isready -q -h "$PGHOST" -p "$PGPORT" 2>/dev/null; then
  ok postgres "pg_isready $PGHOST:$PGPORT"
else
  opt postgres "服务未响应 ($PGHOST:$PGPORT)；用户态实例: make pg-start；系统集群: sudo pg_ctlcluster 18 main start"
fi

echo
echo "== 上游包（只读） =="
if [ -d "$PKG" ]; then
  ok package "$PKG"
  if [ -f "$PKG/source/go.mod" ]; then ok go.mod "存在"; else bad go.mod "缺少 $PKG/source/go.mod"; fi
  n_skills=$(ls "$PKG/runtime/skills" 2>/dev/null | wc -l || true)
  if [ "$n_skills" -gt 0 ]; then ok skills "$n_skills 个"; else bad skills "缺少 runtime/skills"; fi
  if [ -f "$PKG/runtime/redteam/knowledge.db" ]; then ok knowledge.db "$(du -h "$PKG/runtime/redteam/knowledge.db" | cut -f1)"; else bad knowledge.db "缺少"; fi
  if [ -f "$PKG/runtime/redteam/cve.db" ]; then ok cve.db "$(du -h "$PKG/runtime/redteam/cve.db" | cut -f1)"; else bad cve.db "缺少"; fi
  t_n=$(find "$PKG/runtime/nuclei-templates" -name '*.yaml' 2>/dev/null | wc -l || true)
  if [ "$t_n" -gt 0 ]; then ok nuclei "$t_n 个 YAML"; else bad nuclei "缺少 runtime/nuclei-templates"; fi
else
  bad package "缺少 $PKG"
fi
if [ -f "$TARBALL" ]; then opt tarball "$(du -h "$TARBALL" | cut -f1)"; else opt tarball "未找到原始 tar.gz（可选）"; fi

echo
echo "== 工作副本与产物 =="
if [ -f "$SRC/go.mod" ]; then ok src "$SRC"; else opt src "未创建（运行 make bootstrap）"; fi
if [ -x "$ROOT/build/artex" ]; then ok binary "$ROOT/build/artex"; else opt binary "尚未构建（make build）"; fi
if [ -d "$ROOT/run" ]; then opt rundir "$ROOT/run"; else opt rundir "$ROOT/run 尚未创建（make run 会创建）"; fi

echo
if [ "$missing" -ne 0 ] && [ "$SOFT" -eq 0 ]; then
  echo "结果: 有必需项缺失。按 docs/03-runbook.md 补齐后重试（或 --soft 只看报告）。"
  exit 1
fi
echo "结果: 环境检查完成。"

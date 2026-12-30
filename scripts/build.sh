#!/usr/bin/env bash
# 从工作副本（或指定源码根）构建 artex。
# 用法: scripts/build.sh [--frontend] [--bypass] [--out DIR] [--src DIR]
#   --frontend  先重建前端（npm/pnpm）并同步 server/webui/dist
#   --bypass    注入 releaseBypass=1（仅本地测试/CTF 构建，勿分发）
#   --out DIR   输出目录，默认 <工作区>/build
#   --src DIR   源码根，默认 <工作区>/src/artex（先 make bootstrap）
# 依赖: Go（go.mod 要求 >= 1.26.10）；--frontend 还需要 Node 20+。
set -euo pipefail
source "$(dirname "$0")/lib.sh"

FRONTEND=0
BYPASS=0
OUT="$ROOT/build"
SRC_ARG=""
usage() { sed -n '2,8p' "$0" | sed 's/^# \{0,1\}//'; }

while [ $# -gt 0 ]; do
  case "$1" in
    --frontend) FRONTEND=1; shift ;;
    --bypass)   BYPASS=1; shift ;;
    --out)      [ $# -ge 2 ] || die "--out 需要目录参数"; OUT="$2"; shift 2 ;;
    --src)      [ $# -ge 2 ] || die "--src 需要目录参数"; SRC_ARG="$2"; shift 2 ;;
    -h|--help)  usage; exit 0 ;;
    *) die "未知参数: $1（--help 查看用法）" ;;
  esac
done
[ -n "$SRC_ARG" ] && SRC="$SRC_ARG"

have go || die "未找到 go：先安装 Go（见 docs/03-runbook.md）"
[ -f "$SRC/go.mod" ] || die "源码根缺少 go.mod: $SRC（先运行 make bootstrap）"
mkdir -p "$OUT"
OUT="$(cd "$OUT" && pwd)"

if [ "$FRONTEND" -eq 1 ]; then
  have node || die "构建前端需要 Node 20+"
  if have pnpm; then PM="pnpm"; else PM="npm"; fi
  log "构建前端（$PM）..."
  (
    cd "$SRC/web"
    if [ "$PM" = "pnpm" ]; then
      pnpm install --frozen-lockfile
      pnpm run build:static
    else
      npm ci
      npm run build:static
    fi
  )
  [ -d "$SRC/web/out" ] || die "前端静态导出目录不存在: $SRC/web/out"
  rm -rf "$SRC/server/webui/dist"
  mkdir -p "$SRC/server/webui/dist"
  cp -a "$SRC/web/out/." "$SRC/server/webui/dist/"
  log "前端产物已同步到 $SRC/server/webui/dist"
fi

VER="$(cat "$ROOT/VERSION" 2>/dev/null || echo dev)"
lf="-X main.version=$VER"
if [ "$BYPASS" -eq 1 ]; then
  lf="$lf -X github.com/Autumn-27/artex/server.releaseBypass=1"
  warn "已注入 releaseBypass=1（本地测试/CTF 构建，勿分发）"
fi

log "go build → $OUT/artex"
(
  cd "$SRC"
  CGO_ENABLED=0 GOFLAGS="${GOFLAGS:--mod=mod}" \
    go build -tags embedui -ldflags "$lf" -o "$OUT/artex" ./cmd/artex
)
log "构建完成: $OUT/artex（$(stat -c %s "$OUT/artex" 2>/dev/null || echo '?') 字节）"

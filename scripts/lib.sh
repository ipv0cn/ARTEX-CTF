#!/usr/bin/env bash
# 工作区共用函数（由 scripts/*.sh source）。
# 只读取路径与终端输出，不修改任何文件。

set -euo pipefail

_lib_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$_lib_dir/.." && pwd)"
UPSTREAM="$ROOT/upstream"
PKG_NAME="ARTEX-0.4.8-源码与武器知识库-20261211"
PKG="$UPSTREAM/$PKG_NAME"
TARBALL="$UPSTREAM/archive/老魏ARTEX-0.4.8-源码与武器知识库-20261211.tar.gz"

# 可选：加载工作区 .env（KEY=VALUE；不覆盖已存在的环境变量；不入库）
if [ -f "$ROOT/.env" ]; then
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in ''|'#'*) continue ;; esac
    key="${line%%=*}"
    val="${line#*=}"
    case "$key" in ''|*[!A-Za-z0-9_]*) continue ;; esac
    if [ -z "${!key+x}" ]; then
      export "$key=$val"
    fi
  done < "$ROOT/.env"
fi

SRC="${ARTEX_SRC:-$ROOT/src/artex}"

log()  { printf '[%s] %s\n' "$(date '+%H:%M:%S')" "$*" >&2; }
warn() { printf '[warn] %s\n' "$*" >&2; }
die()  { printf '[error] %s\n' "$*" >&2; exit 1; }
have() { command -v "$1" >/dev/null 2>&1; }

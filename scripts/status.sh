#!/usr/bin/env bash
# 打印交接状态：版本 / 环境 / 与上游差异 / 当前工作单元 / 下一步。
# 用法: scripts/status.sh
set -euo pipefail
source "$(dirname "$0")/lib.sh"

echo "== 工作区 =="
echo "  root    : $ROOT"
echo "  version : $(cat "$ROOT/VERSION" 2>/dev/null || echo '?')"
if have git && git -C "$ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  echo "  branch  : $(git -C "$ROOT" branch --show-current 2>/dev/null || echo '(detached)')"
  echo "  commit  : $(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo '(no commit)')"
  echo "  dirty   : $(git -C "$ROOT" status --porcelain 2>/dev/null | wc -l) 项"
fi

echo
echo "== 环境 =="
if have go; then echo "  go      : $(go version)"; else echo "  go      : 未安装"; fi
if have node; then echo "  node    : $(node -v)"; else echo "  node    : 未安装"; fi
if have psql; then echo "  psql    : $(psql --version)"; else echo "  psql    : 未安装"; fi
PGHOST="127.0.0.1"; PGPORT="5432"
if [ -n "${ARTEX_PG_DSN:-}" ]; then
  read -r PGHOST PGPORT <<< "$(python3 -c 'import sys, urllib.parse as u; p = u.urlparse(sys.argv[1]); print(p.hostname or "127.0.0.1", p.port or 5432)' "$ARTEX_PG_DSN" 2>/dev/null || echo "127.0.0.1 5432")"
fi
if have pg_isready && pg_isready -q -h "$PGHOST" -p "$PGPORT" 2>/dev/null; then echo "  postgres: running ($PGHOST:$PGPORT)"; else echo "  postgres: down/unknown ($PGHOST:$PGPORT)"; fi
if [ -x "$ROOT/build/artex" ]; then echo "  artifact: build/artex 已构建"; else echo "  artifact: build/artex 未构建"; fi

echo
echo "== 与上游 source 的差异（make diff 看明细） =="
if [ -d "$SRC" ] && [ -d "$PKG/source" ]; then
  python3 - "$PKG/source" "$SRC" <<'PY'
import filecmp, os, sys
up, src = sys.argv[1], sys.argv[2]
def rels(root):
    out = set()
    for dirpath, _, files in os.walk(root):
        for f in files:
            out.add(os.path.relpath(os.path.join(dirpath, f), root))
    return out
ru, rs = rels(up), rels(src)
added = rs - ru
removed = ru - rs
modified = {r for r in (ru & rs) if not filecmp.cmp(os.path.join(up, r), os.path.join(src, r), shallow=False)}
print("  added=%d modified=%d removed=%d" % (len(added), len(modified), len(removed)))
PY
else
  echo "  缺少 upstream source 或 src/artex"
fi

echo
echo "== 当前工作单元（docs/00-status.md） =="
awk '/^## 当前工作单元/{flag=1} /^## /{if (flag && $0 !~ /^## 当前工作单元/) exit} flag' "$ROOT/docs/00-status.md" 2>/dev/null || true

echo
echo "== 下一步（docs/00-status.md） =="
awk '/^## 下一步/{flag=1} /^## /{if (flag && $0 !~ /^## 下一步/) exit} flag' "$ROOT/docs/00-status.md" 2>/dev/null || true

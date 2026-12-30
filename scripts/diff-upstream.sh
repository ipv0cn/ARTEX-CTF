#!/usr/bin/env bash
# 列出 src/artex 相对上游 source 的新增 / 修改 / 删除文件。
# 用法: scripts/diff-upstream.sh [--stat]
set -euo pipefail
source "$(dirname "$0")/lib.sh"

[ -d "$PKG/source" ] || die "缺少上游 source: $PKG/source"
[ -d "$SRC" ] || die "缺少工作副本: $SRC（先运行 make bootstrap）"

python3 - "$PKG/source" "$SRC" "$@" <<'PY'
import filecmp, os, sys
up, src = sys.argv[1], sys.argv[2]
args = set(sys.argv[3:])
def rels(root):
    out = set()
    for dirpath, _, files in os.walk(root):
        for f in files:
            out.add(os.path.relpath(os.path.join(dirpath, f), root))
    return out
ru, rs = rels(up), rels(src)
added = sorted(rs - ru)
removed = sorted(ru - rs)
modified = sorted(r for r in (ru & rs) if not filecmp.cmp(os.path.join(up, r), os.path.join(src, r), shallow=False))
print("added=%d modified=%d removed=%d" % (len(added), len(modified), len(removed)))
if "--stat" in args:
    sys.exit(0)
for r in added:
    print("A " + r)
for r in modified:
    print("M " + r)
for r in removed:
    print("D " + r)
PY

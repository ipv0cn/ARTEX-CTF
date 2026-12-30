#!/usr/bin/env bash
# 校验工作区结构、脚本语法、配置模板、上游资产与工作副本；不修改任何文件。
# 用法: scripts/verify-workspace.sh
set -euo pipefail
source "$(dirname "$0")/lib.sh"

fail=0
ok()  { printf '  ok    %s\n' "$*"; }
bad() { printf '  FAIL  %s\n' "$*"; fail=1; }

echo "== 结构 =="
for f in AGENTS.md README.md NOTICE.md VERSION CHANGELOG.md Makefile .gitignore .editorconfig .env.example \
         config/config.example.json \
         docs/README.md docs/00-status.md docs/01-architecture.md docs/02-ctf-plan.md docs/03-runbook.md \
         docs/04-handoff.md \
         docs/adr/README.md docs/adr/0001-upstream-vs-src.md \
         upstream/README.md upstream/SHA256SUMS; do
  if [ -e "$ROOT/$f" ]; then ok "$f"; else bad "缺少 $f"; fi
done
for f in scripts/lib.sh scripts/bootstrap-src.sh scripts/check-env.sh scripts/verify-workspace.sh \
         scripts/build.sh scripts/test.sh scripts/status.sh scripts/diff-upstream.sh scripts/pg-local.sh \
         scripts/run-local.sh scripts/smoke.sh; do
  if [ -x "$ROOT/$f" ]; then ok "$f"; else bad "缺少或不可执行: $f"; fi
done

echo "== 交接结构 =="
if grep -q '^## 当前工作单元' "$ROOT/docs/00-status.md"; then ok "docs/00 有当前工作单元"; else bad "docs/00 缺少 当前工作单元"; fi
if grep -q '^## 任务清单' "$ROOT/docs/02-ctf-plan.md"; then ok "docs/02 有任务清单"; else bad "docs/02 缺少 任务清单"; fi

echo "== 脚本语法 =="
for s in "$ROOT"/scripts/*.sh; do
  if bash -n "$s"; then ok "bash -n $(basename "$s")"; else bad "bash -n $(basename "$s")"; fi
done

echo "== 配置模板 =="
if python3 - "$ROOT/config/config.example.json" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as f:
    cfg = json.load(f)
assert isinstance(cfg.get("database"), dict), "database 段缺失"
for k in ("host", "port", "user", "password", "dbname"):
    assert k in cfg["database"], "database.%s 缺失" % k
PY
then
  ok "config.example.json 合法且含 database 字段"
else
  bad "config.example.json 无效"
fi

echo "== 版本 =="
ver="$(cat "$ROOT/VERSION" 2>/dev/null || true)"
if [ -n "$ver" ] && grep -qF "[$ver]" "$ROOT/CHANGELOG.md" 2>/dev/null; then ok "VERSION=$ver 与 CHANGELOG 一致"; else bad "VERSION 为空或 CHANGELOG 缺少 [$ver]"; fi

echo "== 上游资产（只读） =="
if [ -f "$PKG/source/go.mod" ]; then ok "upstream source/go.mod"; else bad "缺少 upstream source/go.mod"; fi
if [ -f "$PKG/runtime/redteam/knowledge.db" ]; then ok "knowledge.db"; else bad "缺少 knowledge.db"; fi
if [ -f "$PKG/runtime/redteam/cve.db" ]; then ok "cve.db"; else bad "缺少 cve.db"; fi
n_skills=$(ls "$PKG/runtime/skills" 2>/dev/null | wc -l || true)
if [ "$n_skills" -ge 60 ]; then ok "skills=$n_skills"; else bad "skills 数量异常: $n_skills"; fi
n_yaml=$(find "$PKG/runtime/nuclei-templates" -name '*.yaml' 2>/dev/null | wc -l || true)
if [ "$n_yaml" -ge 1000 ]; then ok "nuclei yaml=$n_yaml"; else bad "nuclei 模板数量异常: $n_yaml"; fi
if (cd "$UPSTREAM" && sha256sum -c SHA256SUMS >/dev/null 2>&1); then ok "upstream/SHA256SUMS 通过"; else bad "upstream/SHA256SUMS 校验失败"; fi

echo "== 工作副本 =="
if [ -f "$SRC/go.mod" ]; then ok "src/artex"; else bad "缺少工作副本 $SRC（运行 make bootstrap）"; fi
if [ -f "$SRC/go.mod" ] && cmp -s "$SRC/go.mod" "$PKG/source/go.mod"; then
  ok "工作副本 go.mod 与上游一致"
else
  warn "工作副本 go.mod 与上游不一致（若已开始改造属正常）"
fi

echo "== 文档链接 =="
if python3 - "$ROOT" <<'PY'
import re, sys, pathlib
root = pathlib.Path(sys.argv[1])
bad = []
files = [root / "README.md", root / "AGENTS.md"] + sorted((root / "docs").rglob("*.md"))
for p in files:
    if not p.is_file():
        continue
    text = p.read_text(encoding="utf-8")
    for m in re.finditer(r"\[[^\]]*\]\(([^)]+)\)", text):
        target = m.group(1).strip()
        if target.startswith(("http://", "https://", "#", "mailto:")):
            continue
        target = target.strip("<>")
        if not (p.parent / target.split("#")[0]).resolve().exists():
            bad.append((p.relative_to(root), target))
if bad:
    for p, t in bad:
        print("  bad link: %s -> %s" % (p, t))
    sys.exit(1)
PY
then ok "文档内本地链接有效"; else bad "文档存在失效链接"; fi

echo "== Git 忽略规则 =="
if have git && git -C "$ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  if git -C "$ROOT" check-ignore -q "src/artex/go.mod"; then bad "src/artex 被 .gitignore 忽略"; else ok "src/artex 未被 .gitignore 忽略"; fi
  if git -C "$ROOT" check-ignore -q "upstream/README.md"; then bad "upstream/README.md 被 .gitignore 忽略"; else ok "upstream/README.md 未被忽略"; fi
  if git -C "$ROOT" check-ignore -q "upstream/ARTEX-0.4.8-源码与武器知识库-20261211/source/go.mod"; then ok "上游大目录已忽略"; else bad "上游大目录未忽略"; fi
else
  warn "非 git 仓库，跳过忽略规则检查"
fi

echo "== 保密项 =="
if [ -f "$ROOT/config.json" ] || [ -f "$ROOT/run/config.json" ] || [ -f "$ROOT/.env" ]; then
  warn "检测到本地 config.json / run/config.json / .env（应被 .gitignore 排除）"
fi
for pat in config.json jwt.key license.dat ".env" run build upstream; do
  if grep -q "$pat" "$ROOT/.gitignore" 2>/dev/null; then ok ".gitignore 覆盖 $pat"; else bad ".gitignore 未覆盖 $pat"; fi
done

if [ "$fail" -ne 0 ]; then
  echo "结果: 校验失败"
  exit 1
fi
echo "结果: 校验通过"

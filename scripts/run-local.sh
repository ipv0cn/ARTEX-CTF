#!/usr/bin/env bash
# 在 run/ 组装运行时并启动 artex。
# 用法: scripts/run-local.sh [--addr HOST:PORT] [--proxy HOST:PORT] [--no-proxy]
# 环境变量:
#   ARTEX_PG_DSN   PostgreSQL 连接串（必需；或在 run/config.json 写 database）
#   ARTEX_BIN      二进制路径（默认 <工作区>/build/artex）
#   RUN_DIR        运行目录（默认 <工作区>/run）
# 资产：redteam/nuclei-templates 以符号链接引用上游 runtime；skills 为组合目录（上游技能 + src/artex/skills 的 CTF 技能链接），不复制大文件。
set -euo pipefail
source "$(dirname "$0")/lib.sh"

ADDR="127.0.0.1:8787"
PROXY="127.0.0.1:8788"
USE_PROXY=1
usage() { sed -n '2,8p' "$0" | sed 's/^# \{0,1\}//'; }

while [ $# -gt 0 ]; do
  case "$1" in
    --addr) [ $# -ge 2 ] || die "--addr 需要参数"; ADDR="$2"; shift 2 ;;
    --proxy) [ $# -ge 2 ] || die "--proxy 需要参数"; PROXY="$2"; shift 2 ;;
    --no-proxy) USE_PROXY=0; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "未知参数: $1（--help 查看用法）" ;;
  esac
done

BIN="${ARTEX_BIN:-$ROOT/build/artex}"
RUN="${RUN_DIR:-$ROOT/run}"
[ -x "$BIN" ] || die "未找到可执行文件: $BIN（先运行 make build）"
[ -d "$PKG/runtime" ] || die "缺少上游 runtime: $PKG/runtime"
mkdir -p "$RUN/data"

link() { [ -e "$1" ] || ln -s "$2" "$1"; }
link "$RUN/redteam" "$PKG/runtime/redteam"
link "$RUN/nuclei-templates" "$PKG/runtime/nuclei-templates"
link "$RUN/data/tools" "$PKG/runtime/data/tools"

# 组装 run/skills：上游 runtime/skills 全部技能 + src/artex/skills 的 CTF 技能
# （ctf-* 与 solve-challenge），均为符号链接，不复制大文件、不改上游。
# 旧的 run/skills 是指向 runtime/skills 的符号链接时，只删链接本身再建目录；
# 已是真实目录则复用（用户已有内容不删除；同名非符号链接项保留不动）。
if [ -L "$RUN/skills" ]; then
  rm "$RUN/skills"
fi
mkdir -p "$RUN/skills"
sync_skill_links() {
  local src="$1" pattern="$2" d name dst
  [ -d "$src" ] || return 0
  for d in $src/$pattern; do
    [ -d "$d" ] || continue
    name="$(basename "$d")"
    dst="$RUN/skills/$name"
    if [ -L "$dst" ]; then
      ln -sfn "$d" "$dst"
    elif [ ! -e "$dst" ]; then
      ln -s "$d" "$dst"
    fi
  done
}
sync_skill_links "$PKG/runtime/skills" "*"
sync_skill_links "$SRC/skills" "ctf-*"
sync_skill_links "$SRC/skills" "solve-challenge"

if [ -z "${ARTEX_PG_DSN:-}" ] && [ ! -f "$RUN/config.json" ]; then
  die "未配置数据库：设置 ARTEX_PG_DSN，或把 config/config.example.json 复制为 $RUN/config.json 并填写 database 段（见 docs/03-runbook.md）"
fi

export ARTEX_KB_DIR="$RUN/redteam"
export ARTEX_SKILL_DIR="$RUN/skills"
export ARTEX_GATE="${ARTEX_GATE:-0}"

cd "$RUN"
args=(-addr "$ADDR" -data "$RUN/data")
if [ "$USE_PROXY" -eq 0 ]; then
  args+=(-proxy "")
else
  args+=(-proxy "$PROXY")
fi
log "启动 ARTEX: $BIN ${args[*]}"
log "首次使用：打开 http://$ADDR/setup 设置管理员密码，再打开 http://$ADDR/"
exec "$BIN" "${args[@]}"

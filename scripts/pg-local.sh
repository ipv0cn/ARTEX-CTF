#!/usr/bin/env bash
# 管理用户态 PostgreSQL 实例（无需 root）。
# 用法: scripts/pg-local.sh <init|start|stop|status|psql> [db]
# 默认: 端口 5433，数据目录 run/pgdata，日志 run/pg.log，角色 artex
# 环境变量（可写入 .env）:
#   ARTEX_PG_PORT / ARTEX_PG_DATA / ARTEX_PG_USER / ARTEX_PG_PASSWORD
# 依赖: /usr/lib/postgresql/18/bin/{initdb,pg_ctl,psql,createdb}
set -euo pipefail
source "$(dirname "$0")/lib.sh"

PGBIN="${PG_BIN:-/usr/lib/postgresql/18/bin}"
PORT="${ARTEX_PG_PORT:-5433}"
DATA="${ARTEX_PG_DATA:-$ROOT/run/pgdata}"
LOG="${ARTEX_PG_LOG:-$ROOT/run/pg.log}"
PGUSER="${ARTEX_PG_USER:-artex}"
PASS="${ARTEX_PG_PASSWORD:-}"
PGO="-p $PORT -k /tmp -c listen_addresses=127.0.0.1"

needpg() { [ -x "$PGBIN/$1" ] || die "未找到 $PGBIN/$1"; }
needpass() { [ -n "$PASS" ] || die "需要 ARTEX_PG_PASSWORD（写在 .env）"; }

case "${1:-}" in
  init)
    needpg initdb; needpg pg_ctl; needpg psql; needpg createdb
    if [ -e "$DATA/PG_VERSION" ]; then log "已存在: $DATA"; exit 0; fi
    needpass
    mkdir -p "$(dirname "$DATA")" "$(dirname "$LOG")"
    "$PGBIN/initdb" -D "$DATA" -U "$PGUSER" --auth-local=trust --auth-host=scram-sha-256 --encoding=UTF8 --locale=C.UTF-8 >/dev/null
    "$PGBIN/pg_ctl" -D "$DATA" -l "$LOG" -o "$PGO" start >/dev/null
    "$PGBIN/psql" -h /tmp -p "$PORT" -U "$PGUSER" -d postgres -q -c "ALTER ROLE $PGUSER PASSWORD '$PASS';"
    PGPASSWORD="$PASS" "$PGBIN/createdb" -h 127.0.0.1 -p "$PORT" -U "$PGUSER" artex_ctf
    PGPASSWORD="$PASS" "$PGBIN/createdb" -h 127.0.0.1 -p "$PORT" -U "$PGUSER" artex_ctf_test
    log "已初始化并启动：port=$PORT data=$DATA dbs=artex_ctf,artex_ctf_test"
    ;;
  start)
    needpg pg_ctl
    [ -e "$DATA/PG_VERSION" ] || die "未初始化: $DATA（先 scripts/pg-local.sh init）"
    "$PGBIN/pg_ctl" -D "$DATA" -l "$LOG" -o "$PGO" start
    ;;
  stop)
    needpg pg_ctl
    "$PGBIN/pg_ctl" -D "$DATA" stop
    ;;
  status)
    needpg pg_ctl
    "$PGBIN/pg_ctl" -D "$DATA" status || true
    "$PGBIN/pg_isready" -h 127.0.0.1 -p "$PORT" || true
    ;;
  psql)
    needpg psql
    PGPASSWORD="$PASS" "$PGBIN/psql" -h 127.0.0.1 -p "$PORT" -U "$PGUSER" -d "${2:-artex_ctf}"
    ;;
  *)
    sed -n '2,8p' "$0" | sed 's/^# \{0,1\}//'
    exit 1
    ;;
esac

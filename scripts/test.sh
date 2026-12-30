#!/usr/bin/env bash
# 运行工作副本的 Go 单元测试。
# 用法: scripts/test.sh [go test 参数...]
# 环境变量: ARTEX_SRC（默认 src/artex）、ARTEX_PG_DSN（部分测试需要，库名须以 _test 结尾）
set -euo pipefail
source "$(dirname "$0")/lib.sh"

have go || die "未找到 go：先安装 Go（见 docs/03-runbook.md）"
[ -f "$SRC/go.mod" ] || die "缺少工作副本: $SRC（先运行 make bootstrap）"
cd "$SRC"
log "go test ./...（$SRC）"
# 测试二进制默认注入 releaseBypass=1：server 包的 HTTP 测试不经过 license 激活就应放行。
GOFLAGS="${GOFLAGS:--mod=mod}" go test -ldflags "-X github.com/Autumn-27/artex/server.releaseBypass=1" "$@" ./...

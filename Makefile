# ARTEX → CTF Agent workspace
SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help
.PHONY: help bootstrap check-env verify status diff build build-frontend test pg-init pg-start pg-stop pg-status run smoke

help: ## 显示可用目标
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  %-16s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

bootstrap: ## 从上游只读 source 创建工作副本 src/artex（幂等）
	@scripts/bootstrap-src.sh $(if $(FORCE),--force,)

check-env: ## 检查本机构建/运行环境、上游资产与工作副本
	@scripts/check-env.sh

pg-init: ## 初始化本地 PostgreSQL 实例（run/pgdata，端口 5433；需 ARTEX_PG_PASSWORD）
	@scripts/pg-local.sh init

pg-start: ## 启动本地 PostgreSQL 实例
	@scripts/pg-local.sh start

pg-stop: ## 停止本地 PostgreSQL 实例
	@scripts/pg-local.sh stop

pg-status: ## 查看本地 PostgreSQL 实例状态
	@scripts/pg-local.sh status

verify: ## 校验工作区结构、脚本语法、配置模板、上游资产与校验和
	@scripts/verify-workspace.sh

status: ## 打印交接状态（版本 / 环境 / 与上游差异 / 当前工作单元）
	@scripts/status.sh

diff: ## 列出 src/artex 相对上游 source 的改动（新增/修改/删除）
	@scripts/diff-upstream.sh

build: ## 构建 artex（需 Go；产出 build/artex；BYPASS=1 注入本地测试旁路）
	@scripts/build.sh $(if $(BYPASS),--bypass,)

build-frontend: ## 重建前端并同步 dist，再构建二进制
	@scripts/build.sh --frontend

test: ## 运行 Go 单元测试（需 Go；部分测试需 ARTEX_PG_DSN）
	@scripts/test.sh

run: ## 启动本地实例（需 ARTEX_PG_DSN 与 build/artex）
	@scripts/run-local.sh

smoke: ## 对运行中的实例做健康检查
	@scripts/smoke.sh

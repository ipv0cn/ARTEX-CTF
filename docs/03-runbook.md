# 构建与运行手册

## 0. 前置

- Linux x86_64
- Go >= 1.26.10（本机已装 1.27.0，见 §1）
- Node 20+（仅 `--frontend` 重建前端时需要）
- PostgreSQL 18（服务端）+ psql 客户端（本机已起用户态实例，见 §2）
- Python 3（工作区脚本用）
- 磁盘：上游包约 1.7GB + 工作副本 67MB + Go 模块缓存

工作副本：`src/artex/`（由 `make bootstrap` 从 `upstream/…/source` 复制；上游只读）。
下文所有构建 / 测试命令都作用于 `src/artex/`。

## 1. Go

本机现状：Go 1.27.0 已装到 `~/.local/go`，并通过 `~/.local/bin/go` 软链进入 PATH（无需 root）。

新机器安装二选一：

```bash
# 选项 A：发行版包（候选 2:1.27~1）
sudo apt-get update && sudo apt-get install -y golang-go

# 选项 B：官方 tarball（无需 root 的本地安装，本机采用）
curl -LO https://go.dev/dl/go1.27.0.linux-amd64.tar.gz
mkdir -p "$HOME/.local"
tar -C "$HOME/.local" -xzf go1.27.0.linux-amd64.tar.gz
ln -sf "$HOME/.local/go/bin/go" "$HOME/.local/bin/go"
ln -sf "$HOME/.local/go/bin/gofmt" "$HOME/.local/bin/gofmt"
```

验证：`go version`、`make check-env`。

## 2. PostgreSQL

### 2.1 用户态实例（推荐；无需 root）

本机现状：用户态 PostgreSQL 18 实例运行在 `127.0.0.1:5433`，数据目录 `run/pgdata`，
库 `artex_ctf`（运行时）与 `artex_ctf_test`（测试，库名以 `_test` 结尾）。

由 `scripts/pg-local.sh` 管理，凭据来自 `.env`（`ARTEX_PG_PASSWORD`）：

```bash
make pg-init      # 首次：initdb + 启动 + 建角色/两库（需要 ARTEX_PG_PASSWORD）
make pg-start     # 启动
make pg-stop      # 停止
make pg-status    # 状态（pg_ctl status + pg_isready）
scripts/pg-local.sh psql artex_ctf   # 进 psql（密码来自 .env）
```

数据目录与日志：`run/pgdata`、`run/pg.log`（都在 `run/`，不入库，删掉即重置）。
端口与数据目录可用 `ARTEX_PG_PORT` / `ARTEX_PG_DATA` 覆盖。

### 2.2 系统集群（需要 root）

```bash
sudo pg_ctlcluster 18 main start
sudo -u postgres psql <<'SQL'
CREATE ROLE artex LOGIN PASSWORD 'CHANGE_ME';
CREATE DATABASE artex_ctf OWNER artex;
CREATE DATABASE artex_ctf_test OWNER artex;
SQL
```

然后按 §3 改 `ARTEX_PG_DSN` 为 5432。

`schema.sql` 由程序启动时幂等执行（`go:embed`），不需要手工导入。

## 3. 配置

推荐环境变量方式。本机已有 `.env`（不入库，已含生成的口令与 DSN）；新机器：

```bash
cp .env.example .env
# 编辑 .env：ARTEX_PG_PORT / ARTEX_PG_USER / ARTEX_PG_PASSWORD / ARTEX_PG_DSN
```

也可以走配置文件：`mkdir -p run && cp config/config.example.json run/config.json`，填 `database` 段。
`config.json` 查找顺序：`ARTEX_CONFIG` → 当前目录 `config.json` → 二进制同目录 `config.json`。

优先级：**已存在的进程环境变量 > `.env`**（`scripts/lib.sh` 只补未设置的键）。
常用环境变量：`ARTEX_PG_DSN`、`ARTEX_PG_PASSWORD`、`ARTEX_PG_PORT`、`ARTEX_KB_DIR`、`ARTEX_SKILL_DIR`、
`ARTEX_GATE`、`ARTEX_SRC`、`RUN_DIR`、`ARTEX_USER`、`ARTEX_PASS`。

## 4. 构建

先确认工作副本存在：`make bootstrap`（幂等；`FORCE=1` 重建并丢弃改动）。

```bash
make build                 # → build/artex（内嵌工作副本自带的 webui dist）
make build BYPASS=1        # 本地测试 / CTF 构建：注入 releaseBypass=1（勿分发）
scripts/build.sh --frontend   # 先重建前端并同步 server/webui/dist，再构建
```

本机现状：`build/artex` 已按 `BYPASS=1` 构建（`main.version=0.4.8-ctf.0`，约 59.5MB）。

- 必须带 `-tags embedui` 才会内嵌前端（脚本已处理）。
- 改 `src/artex/web/` 后必须重新构建前端并重新编译二进制。
- 首次构建会联网拉取 Go 模块（norma / pgx 等），之后走缓存。

## 5. 测试

```bash
make test                                   # go test ./...（在 src/artex）
scripts/test.sh -run TestFoo ./agent        # 传参给 go test
# 需要 DB 的测试：用 _test 库（本机已建 artex_ctf_test）
source .env && export ARTEX_PG_DSN="postgres://artex:$ARTEX_PG_PASSWORD@127.0.0.1:5433/artex_ctf_test?sslmode=disable"
make test
```

测试二进制（`go test`）强制库名以 `_test` 结尾（`db.guardTestDsn`），否则拒绝连接。
`scripts/test.sh` 自动注入 `-ldflags -X github.com/Autumn-27/artex/server.releaseBypass=1`（server 的 HTTP 测试不依赖激活）。
本机实测 `make test` 全绿（2026-12-30）；首次运行后测试库会建出 `llm_usage` 等 71 张表。
注意：`server` 的 `TestCoreTaskLifecyclePG` 在并行跑包时曾因 3 秒轮询超时失败一次，单独 `go test -run `^TestCoreTaskLifecyclePG$` ./server` 可通过；遇到先单独重跑确认。

## 6. 运行

```bash
make run
# 等价：scripts/run-local.sh --addr 127.0.0.1:8787 --proxy 127.0.0.1:8788
```

`run/` 的组成：`redteam`、`skills`、`nuclei-templates`、`data/tools` 都符号链接到上游 `upstream/…/runtime/`；
`data/` 是本地运行数据，`pgdata/` 是本地 PG 数据。

首次使用：打开 `http://127.0.0.1:8787/setup` 设置管理员密码（登录用户名是 `ARTEX`）。
本机已初始化过管理员口令（存于 `.env` 的 `ARTEX_USER/ARTEX_PASS`，仅本地）。

## 7. 冒烟

```bash
make smoke
ARTEX_USER=ARTEX ARTEX_PASS='你的密码' make smoke   # 已有 .env 时自动带上
```

期望：`/api/health` 返回 `{"ok":true,"service":"artex","version":"0.4.8-ctf.0"}`，`/api/auth/status` 返回 200；
登录后 `/api/tasks`、`/api/stats` 返回 200。
注意：源码里**没有** `/api/version` 路由（"api/version" 只出现在 licenseExempt 列表）；版本号看 `/api/health` 的 `version` 字段。

## 8. 停止与单实例

- ARTEX：前台 Ctrl-C；后台进程用 `pkill -f 'build/artex'`（确认只杀本工作区实例）。
- PostgreSQL 用户态实例：`make pg-stop`。
- 同一数据库 / 同一数据目录只允许一个 ARTEX 实例；重复启动会直接退出。

## 9. 常见问题

| 现象 | 处理 |
| --- | --- |
| 找不到 `go` | 本机用 `~/.local/bin/go` 软链；重开 shell 或检查 PATH |
| 构建报缺少 go.mod | 先 `make bootstrap` 创建 `src/artex` |
| 启动报「未找到数据库配置」 | 本机应有 `.env`；否则设 `ARTEX_PG_DSN` 或创建 `run/config.json` |
| `pg_isready` 连不上 | 用 `make pg-status`；未初始化先 `make pg-init`；本机端口 5433 |
| API 返回 403 需要激活 | 用 `make build BYPASS=1` 重新构建（本地测试 / CTF 用） |
| 首次访问是假 nginx 页面 | 伪装门控开启（非 loopback 默认开）；设 `ARTEX_GATE=0` 或用入口路径 |
| 页面空白 / 旧界面 | 重新构建前端（`--frontend`）并重新编译 |
| 端口占用 | `scripts/run-local.sh --addr 127.0.0.1:8788 --proxy 127.0.0.1:8789` |
| 构建时 `go.mod` 版本不足 | 安装 Go >= 1.26.10（推荐 1.27） |

## 10. 不要做

- 不要运行 `upstream/…/source/_tooling/build_recon_043.py`（路径失效，且会重建覆盖 source 树）。
- 不要把上游 `runtime/data/deploy-defaults.json` 链接进 `run/data`（Windows 渗透部署默认，会覆盖 prompt）。
- 不要把 `.env` / `config.json` / `jwt.key` / `license.dat` 提交进版本控制。
- 不要用 `BYPASS=1` 的构建对外分发（仅本地测试 / CTF）。

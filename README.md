# ARTEX → CTF Agent 工作区

把 ARTEX 0.4.8 改造成 CTF 比赛专用 Agent 的项目工作区。上游发布包只读保存在 `upstream/`，本仓库承载工作副本、文档、脚本与配置模板。

## 当前状态（2026-12-30）

- 阶段：**CTF 解题 Agent 已实现**（DB/API/硬停止/提示词/技能/沙箱/前端 `/ctf`）；全量测试、构建、smoke 通过；待操作者做真实 LLM 验收（见 `docs/00-status.md`）。
- 本机：Go 1.27.0（~/.local/go）；Node 24.24.0 / pnpm 12.26.0；用户态 PostgreSQL 18 运行于 127.0.0.1:5433；Python 3.14.10；build/artex 已构建（约 78MB），运行于 127.0.0.1:8787，smoke 通过（详见 docs/00-status.md）。
- 上游 runtime 缺 `artex` 二进制与 `config.example.json`；`defaults.sql` / `deploy-defaults.json` 是 Windows 部署机产物（见 `docs/01-architecture.md` 第 12 节）。

## 目录

| 路径 | 用途 |
| --- | --- |
| `upstream/` | 只读上游发布包（解包目录 + 归档 + 校验和），详见 `upstream/README.md` |
| `src/artex/` | 可编辑工作副本（67MB，从上游 source 复制） |
| `docs/` | 文档（状态 / 架构 / 方案 / 运行 / 交接 / ADR），索引见 `docs/README.md` |
| `scripts/` | 环境检查 / 构建 / 测试 / 运行 / 冒烟 / 工作区校验 |
| `config/config.example.json` | 运行配置模板 |
| `.env.example` | 本地环境变量模板（复制为 `.env`） |
| `Makefile` | 统一入口（`make help`） |
| `VERSION`、`CHANGELOG.md` | 版本与变更记录 |
| `build/`、`run/` | 构建产物与运行目录，不入库 |

## 快速开始

```bash
make bootstrap              # 若 src/artex 不存在，则从上游 source 复制
make check-env              # 工具链 / PostgreSQL / 上游资产 / 工作副本
cp .env.example .env        # 填 ARTEX_PG_PASSWORD / ARTEX_PG_DSN（.env 不入库）
make pg-init                # 首次：初始化并启动用户态 PostgreSQL（5433）
make build BYPASS=1         # 本地测试 / CTF 构建（详见 docs/03-runbook.md）
make run                    # 首次访问 http://127.0.0.1:8787/setup
make smoke                  # 另开终端
```

## 上游包与校验

- 解包目录：`upstream/ARTEX-0.4.8-源码与武器知识库-20261211/`（67MB source + 1.7GB runtime）
- 归档：`upstream/archive/老魏ARTEX-0.4.8-源码与武器知识库-20261211.tar.gz`（587MB）
- 校验：`cd upstream && sha256sum -c SHA256SUMS`（`make verify` 会自动执行）
- 来源：ARTEX-private 0.4.3 权威源码 + 0.4.8 二进制增量还原 + 发布包运行时资产
- 许可：ARTEX 为商业授权软件；见 [NOTICE.md](NOTICE.md)。本仓库仅用于本地研究与改造，不再分发上游资产。

## 约定

- 上游只读，改动只在 `src/artex/`（ADR 0001）。
- 状态/进度只写在 `docs/00-status.md`；本文件与 `docs/README.md` 不记录进度。
- 重建工作副本：`make bootstrap FORCE=1`（会丢弃 src 改动）。

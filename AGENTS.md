# ARTEX CTF Agent 工作区

目标：把 ARTEX 0.4.8（AI 自主渗透平台）改造成专门面向 CTF 比赛的 Agent。

## 先读（按需打开，不靠对话记忆）

1. `docs/00-status.md` — 阶段、已核实事实、下一步、未决问题。**每次会话开工先读，改动后更新。**
2. `docs/01-architecture.md` — 源码结构、数据流、改造落点索引。
3. `docs/02-ctf-plan.md` — 目标 / 里程碑 / 验收 / 待定项。
4. `docs/03-runbook.md` — 环境、构建、数据库、启动、冒烟、排障。
5. `docs/05-ctf-design.md` — CTF 改造设计（实现前先看；待确认项在文末）。
6. `docs/06-reuse-research.md` — 可复用资产与调研（逐点讨论的证据）。
7. `docs/07-lean-architecture.md` — CTF 解题 Agent 架构 v0.3（保留 ARTEX 架构；专精解题；待确认）。
8. `docs/08-hard-stop-and-ui.md` — flag 通过即停的硬规范；前端 UI 改造方案。
9. `docs/09-challenge-management.md` — 题目管理深度调研 + 设计；CTF 解题 UI（题单/工作台/题库管理）。
10. `docs/10-ui-redesign.md` — 前端 UI 改造确定版（/ctf 题单/工作台/题库管理、任务下发 UI 流程）。
11. `docs/11-implementation-plan.md` — 实施改动方案（已确认决策、后端/前端/Agent 文件级清单、阶段与验收）。
12. `docs/README.md` — 文档索引；`docs/adr/` — 决策记录。

## 目录

| 路径 | 用途 |
| --- | --- |
| `upstream/` | **只读**上游发布包：解包目录 + `archive/` tar.gz + `SHA256SUMS` |
| `src/artex/` | 可编辑工作副本（由 `make bootstrap` 从上游 source 复制） |
| `docs/` | 状态 / 架构 / 方案 / 运行手册 / ADR |
| `scripts/` | bootstrap / check-env / verify / status / diff / build / test / pg-local / run / smoke |
| `config/config.example.json` | 运行配置模板 |
| `build/`、`run/` | 构建产物与本地运行目录，不入库 |
| `VERSION`、`CHANGELOG.md` | 版本与变更记录 |

## 硬规则

- `upstream/` 只读。所有源码改动只在 `src/artex/`；重置工作副本用 `make bootstrap FORCE=1`（或 `scripts/bootstrap-src.sh --force`，会丢弃 src 改动）。
- 不运行 `upstream/.../source/_tooling/build_recon_043.py`（路径写死为不存在的 `/home/xiaoliu/...`，且会重建 source 树）。
- 不把 `.env`、`config.json`、`jwt.key`、`license.dat`、运行数据、构建产物纳入版本控制。
- 未经操作者明确要求，不创建 git commit、不 push。
- 大文件（tar.gz 587MB、runtime 1.7GB）不复制；用符号链接或直接引用。
- 命令与结论先实测，再写进 `docs/00-status.md` 的验证记录；未实测的标“未验证”。
- 需要真实 LLM / PostgreSQL / 靶场时按 `docs/03-runbook.md` 配置，不臆造密钥。
- 回复用简体中文；代码标识符、命令、日志保持原样。

## 交接协议（停止 / 切换会话前）

- 状态与进度只写 `docs/00-status.md`（「当前工作单元」「验证记录」「下一步」）；任务勾选在 `docs/02-ctf-plan.md`。
- 停止前：更新 WIP → 勾选任务 → 新决策写 `docs/adr/` → `make verify` → `make diff` 复核 → 写清「接手第一步」与阻塞。
- 新会话接手：读本文件 → `docs/00-status.md` → `make status` → `make verify` → 按「接手第一步」继续；无 WIP 时按「下一步」选第一项。
- 完整清单：`docs/04-handoff.md`。

## 常用命令（工作区根执行）

| 命令 | 作用 |
| --- | --- |
| `make bootstrap` | 上游 source → `src/artex`（幂等；`FORCE=1` 重建） |
| `make check-env` | 工具链 / PostgreSQL / 上游资产 / 工作副本检查 |
| `make pg-init` / `pg-start` / `pg-stop` / `pg-status` | 用户态 PostgreSQL（run/pgdata，端口 5433，无需 root） |
| `make verify` | 工作区结构、脚本语法、配置模板、上游资产、校验和 |
| `make status` | 打印交接状态（版本 / 环境 / 与上游差异 / 当前工作单元） |
| `make diff` | 列出 src/artex 相对上游 source 的改动 |
| `make build` | 构建 `build/artex`（需 Go）；本地测试 / CTF 用 `make build BYPASS=1` |
| `make build-frontend` | 先重建前端 dist 再构建 |
| `make test` | 运行工作副本 Go 单元测试（需 Go） |
| `make run` | 启动本地实例（需 `ARTEX_PG_DSN` 或 `run/config.json`） |
| `make smoke` | 对运行中的实例做健康检查 |

当前状态：CTF 解题 Agent 已实现（docs/11 P1–P8）；全量 `make test`、`go build`、`make build-frontend`、`make smoke` 通过；待操作者真实 LLM 验收。先读 `docs/00-status.md` 与 `docs/11-implementation-plan.md` §11。

# P0 基线记录（2026-12-31）

> 用途：P0/P1 瘦身执行前的基线；后续阶段的"改前/改后"对比以此为准。
> 基线提交：`27fd9c85`（`main`，工作树未改动前）。审阅方式：只读统计；本环境**没有 Go 工具链**，未能执行 `go build` / `go test` / `scripts/verify.sh`，详见 §2。

## 1. 体量基线

| 指标 | 值 | 采集方式 |
|---|---|---|
| HEAD | `27fd9c85 refactor!: fetch ffuf wordlists from SecLists at build time` | `git log -1` |
| 受版本控制文件 | 3073 | `git ls-files \| wc -l` |
| 工作树体积（不含 `.git`） | 49 MB（含 `.git` 约 98 MB） | `du -sh --exclude=.git .` |
| 顶层目录 | 40+（详见 [CODEMAP](../CODEMAP.md) §2） | — |
| 源码行（首轮统计 .go/.ts/.tsx/.js/.py/.sh 等，含测试） | 约 90 万行 | 首轮扫描 |
| `server/` | 600 个 `.go`（422 个测试）；178,480 行（测试 106,613 行，占 60%） | 审阅统计 |
| `agent/` | 463 个 `.go`（299 个测试）；164,372 行（测试 92,541 行，占 56%）；无子目录 | 审阅统计 |
| `skills/` | 23 个目录 | `ls skills` |
| `docs/` | 57 个文档 + 本审阅目录 | — |

### 1.1 路由计数（复核）

- 源码静态统计：`server/*.go`（非测试）共 **346 处 `s.handle(` 调用**，其中 1 处在 `server/side_questions.go:371` 的 3 路径 × 3 方法循环里，运行时展开为 9 条。
- 因此运行时 `/api/*` pattern 约 **354 条**（345 个单次注册 + 1 个循环展开 9 条）。此前审阅笔记写的 345 是"单次调用/字面量注册"口径，未展开该循环；`docs/ARCHITECTURE.md` 原写的 `~270 routes` 已过时（P0 已改为约 354）。
- 公开路由恰为 7 条（已有保护测试，见 §3）：`GET /api/auth/status`、`POST /api/auth/init`、`POST /api/auth/login`、`POST /api/auth/change-password`、`POST /api/auth/logout`、`GET /api/health`、`GET /api/ready`。

### 1.2 工具种子

- 工具种子由 `agent/toolcatalog.go:89 BuiltinToolSeeds()` 生成，`defaultUnbound = {"goal_met": true}`（`agent/toolcatalog.go:83`）。
- 种子精确清单需要运行 Go 才能输出（`go test`/小工具）；本环境无 Go，**清单待在具备 Go 的环境补齐**。静态可见各 agent 来源：`mainagent` / `planning` / `worker` / `goals` / `auto` / `pentest`。

## 2. 工具链与验证状态（本环境）

| 工具 | 状态 |
|---|---|
| `go` / `gofmt` | **不存在**（`PATH` 中无；`/usr/local`、`/usr` 下未找到），故 `go build ./...`、`go test ./...`、`scripts/verify.sh` 均未运行 |
| `node` / `npm` | 存在：node `v26.15.1`、npm `11.21.3`；`web/node_modules` **不存在**；`~/.npm` 有 1.3G 缓存，可尝试 `npm ci --offline` |
| `docker` / `podman` / `shellcheck` | 不存在 |
| `python3` | `/usr/bin/python3` 存在 |

**结论**：本环境只能做静态核对与文档/路径类变更；任何 Go 代码改动在提交前都无法本地编译验证，需在有 Go 的环境跑 `go build ./... && go test ./...` 或 `scripts/verify.sh`（基线参考命令：`ARTEX_GO_TEST_P=1 bash scripts/verify.sh`）。这是 P1 中需要改 Go 代码的条目（clihelp、vedascatalog、skills 种子、scripts 关联测试）**暂停并与所有者协商**的原因。

## 3. 已有保护性测试（P0 复核，无需新增）

`server/routes_test.go` 已覆盖 P0 计划中的"Public 路由恰为 7 条"：

- `server/routes_test.go:22-30` `wantPublicRoutes`（7 条）；
- `:34 TestEveryRouteHasPermission`：断言路由数下限（≥250）、权限只有 Public/Authenticated、Public 集合恰等于 `wantPublicRoutes`，并逐条请求 `requireAuth` 验证豁免与实际 Public 权限一致；
- `:80 TestNoRawRouteRegistration`：禁止绕过 `Server.handle` 的裸 `HandleFunc` 注册（仅允许 `routes.go` 内部与根 mux 两条固定路由）；
- `:139 TestHandlerDeniesAuthenticatedRoutesWithoutSession`：所有认证路由无会话回 401；
- `:162 TestUntaggedRouteIsForbidden`、`:232 TestHandleWithoutPermissionPanics`。

**P0 未新增测试文件**：上述断言已存在且覆盖目标；因本环境无 Go 无法执行，记录为"待验证"，不重复造轮子。

## 4. 安全边界文件清单（后续阶段 diff 审计用）

以下目录/文件在瘦身各阶段提交前需确认 `git diff` 无行为改动（除所有者批准的边界项）：

- 边界实现目录：`sandbox/`、`landlock/`、`intercept/`、`guard/`、`egress/`、`egress-guard/`、`evidence/`、`oob/`、`wire/`、`hardening/`
- 鉴权/密钥：`server/auth.go`、`server/routes.go`、`server/perm/`、`server/principal.go`、`server/isolation*.go`、`server/execpriv*.go`、`server/env_scrub.go`、`server/envseal*.go`、`db/secrets.go`
- 目标/作用域：`db/target_pins.go`、`db/task_scope_egress.go`、`db/task_path_scope.go`、`db/intercept.go`、`db/turbo.go`、`server/target_egress_grant.go`、`server/sandbox.go`、`agent/network_access.go`、`agent/path_access.go`、`agent/sandbox.go`、`agent/webfetch.go`、`agent/http_precheck.go`
- 证据/流量：`traffic/`、`evidence/`、`server/finding_traffic.go`、`db/finding_traffic.go`
- agent 安全件：`agent/sandbox_shell.go`、`agent/sandbox.go`、`agent/goal_gate.go`、`agent/untrusted_*.go`、`agent/data_envelope.go`

## 5. 路由簇 → UI 页面 → CTF 需要（P0 清单底稿）

> 来源：[02-server.md](02-server.md) §2/§4；"CTF 需要"用于后续 P2/P4 前端与路由下线验收。

| 路由簇（代表前缀） | 主要 UI 页面 | CTF 需要 | 备注 |
|---|---|---|---|
| `/api/auth/*`、`/api/health`、`/api/ready` | login / setup | 是 | 7 条公开路由 |
| `/api/tasks*`（control/goals/constraints/scope/intents/credentials/…） | Tasks / Task detail | 是 | 任务控制核心 |
| `/api/exploration/activity*`、`/api/exploration/*`（graph/nodes） | Task detail（sessions/graph） | 是 | SSE 活动流 |
| `/api/exploration/findings*`、`/api/assets*` | Findings / Assets | 是 | companies 簇偏企业 |
| `/api/companies*`、`/api/asset-intercept/*` | Assets | 部分 | 资产黑名单属安全边界，保留 |
| `/api/traffic*`（replay/stream/blob/rewrite-rules/hooks/sessions/HAR/retention） | Traffic | 是 | 证据链核心 |
| `/api/intercept/*`、`/api/target-gate/*` | Intercept / Approvals / Settings | 是 | 审批门（边界） |
| `/api/workspace/*`、`/api/uploads/*`、`/api/chat/upload` | Workspace / Chat | 是 | 文件操作 |
| `/api/conversations*`、`/api/{id}/side-questions*`、`/api/report` | Chat | 是 | 人机协作 |
| `/api/browser/*`（status/stream/start/control/input） | Browser | 可选 | 验证码/OTP 接管 |
| `/api/agents*`、`/api/tools*`、`/api/skills*`、`/api/mcp*`、`/api/visibility/*` | System：Agents/Tools/Skills/MCP | 是（MCP 可选） | 运行配置 |
| `/api/llm*`、`/api/tokens/*`、`/api/llm/records*`、`/api/llm/context/*` | System/LLM、LLM Records | 是 | `llm_records` 默认关 |
| `/api/settings*`、`/api/sandbox/worker-memory-profiles`、`/api/proxy-pool*` | System/Settings | 是 | 安全设置不可删 |
| `/api/task-archives*`、`/api/tasks/{id}/archive` | Tasks（归档） | 保留（P4） | S3 分支待优化 |
| `/api/notify/*`、`/api/chat-bridges*` | System/Notify、Chat Bridge | 否 | P2 移出候选 |
| `/api/sync/scopesentry/*` | Function/Sync | 否 | 企业资产同步 |
| `/api/tasks/{id}/coverage*`、`/lessons`、`/dreamer/*`、`/jepa*` | Task detail / 研究页 | 否 | CTF 模式已关；P3 候选 |
| `/api/logs*`、`/api/buildinfo`、`/api/stats` | Logs / Dashboard | 是 / 部分 | 排障用 |
| `/api/exploration/findings/*/poc-bundle`、`verify-replay`、`retests` | Findings detail | 是 | 证据复现 |

## 6. P0 文档改动清单（本次）

- `docs/ARCHITECTURE.md`：Package map 补 `archivestore`、`cvss`、`telemetry`、`chatbridge`、`internal` 行；`server` 行路由数改为约 354。
- `docs/ctf-mode.md`：新增"Where these branches live"代码索引，逐条对应实际分支（验证文档与实现一致）。
- `docs/CODEMAP.md`、`docs/SLIMMING-PLAN.md`：路由计数口径修正为约 354（345 单次注册 + 1 个循环展开 9 条）。
- 本文件：基线数字、工具链状态、已有保护测试、安全边界文件清单、路由簇清单。

## 7. 待办（需所有者协商）

- 本环境无 Go 工具链：P1 中涉及 Go 代码的条目（clihelp 英文化、vedascatalog 删除、skills 种子与测试联动、scripts 关联的 server 测试与 CI/verify 清理）无法本地编译验证，需确认是否继续盲改或延后/安装 Go。
- `web/` mock 模式删除涉及 25 处引用（api/auth/proxy/pages/tests/scripts），属 P1 中风险最高项；`web/node_modules` 缺失，需确认是否尝试离线安装依赖后再改。

# ARTEX-CTF 瘦身方案（提案 v1，待所有者批准）

> 日期：2026-12-30　依据：[docs/CODEMAP.md](CODEMAP.md) 与 [docs/review-notes/](review-notes/) 的 10 份分组审阅。
> **状态：P0、P1、P1b、P2、P3 已执行（P3 清除 JEPA、LLM 录制/上下文遥测、全局资产拦截、企业管理、sandbox 运行时、覆盖率/前沿、影响 oracle、实验件与噪声层）（见 §0.5），P4 及以后仍是提案。** 按 [AGENTS.md](../AGENTS.md) 与 [docs/PLAN-ctf-focus.md](PLAN-ctf-focus.md)，P3 需所有者明确说"开始"才动；凡涉及授权模型或安全边界的改动单独列出（§6），不混入瘦身默认动作。

---

## 0. 结论先行

1. **顺序**：P0 基线 → P1 零风险清理（死配置/文档/截图/演示/企业技能）→ P2 运营与企业外围整目录移出 → P3 研究/实验件与核心包内非 CTF 能力（先默认关再删）→ P4 场景件 P3 归置（移动为主）→ P5 `archivestore` 优化（P4 独立项，需单独点头）。
2. **CTF 主链与全部安全边界不动**：agent 循环、双图、流量录制与证据链、intercept/target gate、sandbox/landlock/egress、认证与密钥、`wire/`、`oob/` 一律保留；**不为瘦身放宽任何边界，也不顺手删安全件**。
3. **重要预期管理**：
   - 真正减少源码量的主要在 P2/P3（合计约 2–4 万行含测试，占首轮统计源码约 90 万行的 2%–4%）；**P4 是目录归置，不减少代码总量**（约 6 万行只是搬到 `plugins/`）。
   - 当前 CTF 任务已在 [`docs/ctf-mode.md`](ctf-mode.md) 中关掉覆盖率门、stateful guard 租约、重复请求预占、停滞告警、封禁暂停、gate_constant 等节奏类行为（[`agent/ctf_mode.go`](../agent/ctf_mode.go) + server 侧分支），因此 P3 删除这些常驻代码**不改变 CTF 现有行为**，收益是维护面与编译面。
   - 若目标是要显著缩小体量，最大块是 `server/`（422 个测试文件、106,613 行，占 178,480 行中的 60%）与 `agent/`（299 个测试文件、92,541 行，占 164,372 行中的 56%）的测试组织，以及 `intercept/stateful_guard*`（约 1 万行）——这些要么是安全件，要么是边界默认值，需单独立项与裁决。
4. **仓库物理体积**：工作树 49 MB（含 `.git` 98 MB），3073 个受版本控制文件。最大可移物理体积是 `screenshots/`（3.0 MB）、`codegraph/`（1.5 MB）、`docs/`（1.0 MB）、`scripts/`（0.8 MB）；候选目录合计约 7.4 MB（详见 §1）。

---

## 0.5 执行状态（更新于 2026-12-31）

> 本节只记录"做到哪一步"，不改动下文的技术判断与红线。提交号以 `git log` 为准（基线提交 `27fd9c85` 之后）。

| 阶段 | 状态 | 提交 | 说明 |
|---|---|---|---|
| **P0 基线** | ✅ 已完成 | `32fb6ca9`、`9a646386` | `docs/CODEMAP.md`、`docs/SLIMMING-PLAN.md`（本文件）、`docs/review-notes/`（10 份分组笔记 + `00-baseline.md`）；`docs/ARCHITECTURE.md` 包表补 5 行 + 路由数 ~270→~354；`docs/ctf-mode.md` 增加"分支住在哪"的代码索引表。**未新增测试**：`server/routes_test.go:22` 已断言 Public 路由恰 7 条（见 baseline §3）。工具种子精确清单待在具备 Go 的环境补齐。 |
| **P1 清理（原称零风险）** | ✅ 已完成 | `458158b7`、`63b705e5`、`19e57dcb`、`d1938241`、`ce2f1165`、`3edd0136` | 逐项见下表。其中三项实为 breaking（CLI/VEDAS、企业技能、scripts），并非严格"零风险"；均已由所有者批准。 |
| **P1b i18n 空壳清理** | ✅ 已完成 | `3affb2c6` | `web/src/i18n/` 已删（27 行 `t()` 直通 + `direction`/`intlLocale`）。129 个文件变更（128 改 + 1 删）：3,720 处字面量 `t()` 还原为原串、805 处带变量的改模板字符串、15 处动态调用改为其表达式、51 处 `intlLocale` 固定 `"en-US"`、`AppDirectionProvider` 固定 `ltr`；`web/src/scripts/generate-theme-presets.ts` 不再生成 `t("Default")`，`web/src/lib/preferences/theme.ts` 随之重新生成。可见英文文案无变化；`web/src` 已无 `@/i18n` import。 |
| **P2 运营/企业外围移出** | ✅ 已完成（**改为删除，未移出**） | `c8a96d10`（web 三页）、`2b039487`（web CVSS 字段）、`92a83f70`（后端+集成+清理，190 文件） | 所有者裁决：`chatbridge/`、`notify/`、`extension/`、`deploy/helm`、ScopeSentry 同步与 CVSS 评分**整块删除**，不建 `integrations/`——原提案的"移目录"方案作废。逐项落点见下方 P2 明细。 |
| **P3 研究/实验件** | ✅ **已执行**（JEPA、LLM 录制/上下文遥测、全局资产拦截、企业管理、sandbox 运行时、覆盖率/前沿、影响 oracle、实验件、噪声层均已清除） | `dc1ba1a0`（JEPA，80 文件/约 11.9k 行）、`bd84c51b`（LLM 录制+`llm_context`，47 文件/约 3.9k 行）、修复 `4a3e833e`、`647e6d60`；**P3 第二批**（所有者另行指示）：`696443bd`（全局资产拦截）、`d98825fa`（公司 DB 层 + 迁移 `0051`）、`92b55699`（公司 server/agent）、`4269ef01`（公司 web）、`ce68e36d`（资产拦截测试改 task 级）、`127f1891`（MCP 公司工具/参数）、`52b681c4`（db 剩余公司读路径）、`8c0833f0`（benchmark 脚本改用 task scope）、`389c82d6`（sandbox 运行时与 runner 服务整体删除）、`fd4da760`（覆盖率/前沿、影响 oracle、实验件与噪声层删除，见下）；P3 各子项已全部执行；本批 verifier2 定向复验最终 **PASS**（`8d0b408c`，见验证状态段）。P3 各子项已全部执行（见 `fd4da760` 行与遗留）。 |
| **删除 P3 剩余研究/实验件与 A 类残留**（所有者已批准 A+B） | ✅ 已完成 | `fd4da760`（285 文件，+599/−61,481；后续修复 `9dcc2793`、`f393ff35`） | B1：覆盖/前沿全套（`agent/coverage*.go`、`frontier*`、`discovery_gate.go`、`db/coverage_*`、`server/coverage_frontier.go`、4 条 coverage 路由与 handler、报告 Coverage/Residual 段、ingest coverage seed、web coverage/frontier、MCP coverage/frontier 工具）与影响 oracle 三件套（`record_finding` 不再 refuse/doubt；`clean_room_replay` 保留回放+quote/baseline；`negation_audit` 留核心。B2：dreamer/noa/puct/toolrag/tournament/triage/lessons(rsi)/task_outcome + web dreamer 组件/脚本；旧表与旧迁移保留停写、不 DROP、不新增迁移。B3：`traffic/{pace,stagnation,target_health,target_ban,bash_preempt,latency_oracle}.go`、`server/{stagnation,target_ban,target_health_probe}.go`；必要能力迁 `traffic/{body_diff,proxy_hooks,bash_calls}.go`、`server/{host_signals,traffic_links,target_probe}.go`；`egress/` 保留。A：删 `.coderabbit.yaml`、`start.bat`、bot/stale workflow 与 `scripts/test-bot-*.sh`；`sandbox.ProxyName`→`EgressProxyHost`；清 `cancelcause.go`/`mcp_sandbox.go` 旧文案；删已废 env（`ARTEX_BASH_PREEMPT_REPEAT`、`ARTEX_HYPOTHESIS_*`、`ARTEX_RSI_LESSONS`、`ARTEX_TOOL_RAG*`、`ARTEX_PUCT_SCHEDULER` 等）。**API breaking**：`task_mode` 仅 `goal`/`ctf`；MCP 去 coverage/frontier 工具与 `task_mode`/`coverage_profile` 参数。**保留且未放宽**：target gate、egress deny、`task_scope_egress` fail-closed、operator scope/path_scope 审批、never、intercept、认证密钥、LLM `llm_usage`/`/api/tokens/*`、资产清单与资产图、facts/evidence。**遗留（按现状）**：① 旧文案已由 `9dcc2793`/`f393ff35` 清理（`agent/worker.go`/`planner.go`/`recon_brief.go`/`tools_insert.go`/`server/orchestration.go` 等改为保留工具；`skills/finding-evidence`、`skills/greybox-source` 与 `scripts/benchmark/README.md` 同步；android 技能仍提 `record_coverage`/frontier，本轮未改）；② `/api/tasks/{id}/asset-refs` 端点已删除（`9dcc2793`）；③ `intercept/runtime_egress.go` 的 `WithRuntimeEgress`/`AbortSandboxUnavailable` 仍未动（sandbox 死路径，涉及 target gate，待所有者拍板）。**verifier6 延迟验证最终 PASS**（见验证状态段）。 |
| **删除 sandbox 运行时与 runner 服务**（所有者指令"sandbox 直接删掉"，安全边界） | ✅ 已完成 | `389c82d6`（166 删 / 105 改） | 删除 `sandbox/` 运行时（client/docker/docker_mcp*/docker_memory/docker_network_reclaim/extra_binds/kube/kube_client/landlock_policy/panel_dial/proxy/runner/upstream/wire_host/mcp）、`sandbox/rea/`、`cmd/artex-{runner,egress-proxy,exec-wrap,mcp-bridge,nmap}`、`docker/Dockerfile.{runner,worker,egress-proxy,mcp-rea}`、`agent/sandbox_shell.go(+test)`、`agent/sandbox_proxy.go` 及 agent/server 专项测试；`sandbox/{policy,never,validate,types,adbfilter}.go` 缩为共享安全类型，`agent/sandbox.go` 重写为本地执行核心，`cmd/artex/main.go`/`server/sandbox.go`/`mcp_sandbox.go` 去掉 runner/required 分支（API 保留 `sandbox_mode=off`、`sandbox_required=false` 字段），`release.yml` 删 sandbox-images job，`.env.example`/`docker-compose.yml` 删 `ARTEX_SANDBOX*` 与 `ARTEX_PAUSED_SANDBOX_IDLE_WAIT`，新增 `docker/Dockerfile.android`。`ARTEX_SANDBOX`/`ARTEX_SANDBOX_INTERACTIVE_SHELL` 开关与 `SandboxRequired()` **已删除**，不再有 required 路径、也不再支持自备 runner。**保留且未放宽**：`landlock/` 包、`path_access` 与 `task_path_scope` 审批、target gate、egress deny、`task_scope_egress` fail-closed、operator scope 审批、never、intercept、认证密钥、`traffic` 的 `ARTEX_EGRESS_UPSTREAM_PROXY` 录制代理能力。**breaking**：per-task 容器沙箱与 `ARTEX_SANDBOX*` 移除；单容器模式无 per-task 隔离。**verifier5 延迟验证最终 PASS**（见验证状态段）；遗留/待办：① `docker/Dockerfile.android` 未接 `release.yml`/CI/compose 且根 `Dockerfile` 未装 adb/platform-tools/frida（单容器镜像暂缺 Android 工具链）；② 过时命名/文案：`sandbox/types.go:44` 的 `ProxyName`、`agent/cancelcause.go:34`、`server/mcp_sandbox.go:13`。 |
| **P4 场景件归置** | ⛔ 未开始 | — | 同上；布局名未定。 |
| **P5 `archivestore` 优化** | ⛔ 未开始 | — | 保留归档；需所有者单独点头。 |
| §5 边界裁决项 1–11 | ⛔ 1–3、5–7、9–11 未动；**第 4 项已执行**；**第 8 项已失效** | `92a83f70`、`3c63789e` | 第 4 项（`egress-guard/` + `docker-compose.egress.yml`）经所有者批准删除（`3c63789e`，同提交把 compose 收敛为单文件）；第 8 项（插件 `redactHeaders` 默认关）随 `extension/` 删除失去对象；其余未动。 |
| **compose 收敛为单文件 + `egress-guard` 移除**（边界裁决第 4 项） | ✅ 已完成 | `3c63789e` | 只保留 `docker-compose.yml`（顶层 `default: {}` 修 `podman-compose`）；Ghidra 折入主文件 `ghidra` profile（`COMPOSE_PROFILES=ghidra`，`ARTEX_GHIDRA_URL` 默认空=不暴露工具）；六个 overlay、`egress-guard/`、`server/egress_guard_export.go`(+test)、`-export-egress-guard-scope`、`server/isolation.go` 的 `EGRESS_MODE` 警告等删除。**保留**：`ARTEX_EGRESS_NET`，task 级 egress/target gate/sandbox 边界未变。**verifier3 延迟验证最终 PASS**（见验证状态段；compose 配置与渲染为静态/解析自测，未实际跑 docker/podman）。 |
| **移除宿主 `docker.sock` 挂载与 compose 内 runner 沙箱**（所有者决定，安全边界） | ✅ 已完成 | `3eefc317`（注释清理 `37474ee3`） | 挂宿主 `docker.sock` 等于交出宿主 root，故 `docker-compose.yml` 改为单容器：只剩 `postgres`/`artex`（`ghidra` 仍 `profiles: ["ghidra"]`），删除 `artex-runner`/`artex-worker`/`artex-egress-proxy` 服务、`ARTEX_DOCKER_SOCK` 挂载、`ARTEX_RUNNER_TOKEN`/`ARTEX_RUNNER_URL`/`ARTEX_CAPTURE_*` 与 `runner-net`/`egress-net`/`capture-net`；`artex` 默认 `ARTEX_SANDBOX=${ARTEX_SANDBOX:-off}`（**代码默认仍 `required` fail-closed 未改**）；`install.sh`/`update.sh` 仅建/启 postgres+artex，删 `scripts/test-runner-token.sh`、`scripts/test-docker-sock.sh`。**保留**：`sandbox/`、`agent/sandbox.go`、`server/sandbox.go`、`cmd/artex-runner`、`docker/Dockerfile.*` 与 `ARTEX_SANDBOX=required` + 自备 runner 路径。**单容器模式无 per-task 隔离**（无只读 rootfs、cap_drop、每任务 egress 代理/独立网络）。**verifier4 延迟验证最终 PASS**（见验证状态段；本机无 docker/podman，渲染用例 SKIP）。 |

P1 明细（对应 §3 P1 的 1–7 条）：

| §3 P1 条目 | 状态 | 提交 | 落点 |
|---|---|---|---|
| 1 删 `docker-compose.bench.yml` | ✅ | `63b705e5` | 已删；`sandbox/sandbox_test.go` 的排除注释同步删除 |
| 2 `screenshots/` → `docs/images/` | ✅ | `458158b7` | 12 张图 + README 链接；已失效的 `!screenshots/**` CI 路径过滤随后一并清除 |
| 3 删 `docs/examples/artex.service`、`docs/local-systemd-deployment.md` | ✅ | `63b705e5` | 已删 |
| 4 `internal/clihelp` | ✅ 直接删除 | `19e57dcb` | **breaking**：`ARTEX_CLI_LOCALE` 不再读取，CLI 帮助/横幅英文 only；`docker/Dockerfile.worker` 不再 COPY 该包 |
| 5 删 `internal/vedascatalog` + 4 个 scripts | ✅ | `19e57dcb`、`3edd0136` | **breaking**：`-vedas-*` 五个标志与 `docs/vedas-catalog.md` 移除；`posture_check.py`/`assessment_waf_check.py`/`docker-memory-lab.sh`/`submission_review/` 及其测试、examples、CI 步骤与 `scripts/verify.sh` 条目一并删；`server/native_http_handoff_test.go` 改为 Go 内联断言。孤儿 fixture `internal/vedascatalog/testdata/product.yaml` 随后一并删除。 |
| 6 删 6 个企业向 skills | ✅ | `d1938241` | **breaking**：`skills/` 现 17 个目录；`db/db.go` 可见性映射与 `db/skill_visibility_test.go`、`server/shipped_skills_test.go` 同步。ScopeSentry 的**数据源 MCP 行**仍由 `db/schema.sql` 播种，面板 `/api/sync/scopesentry/*` 仍在（属 P2 议题） |
| 7 删 web 演示 mock | ✅ | `ce2f1165` | `NEXT_PUBLIC_MOCK`、`web/src/lib/mock/`（约 8,020 行含测试）、api/auth/proxy/next.config 的 mock 分支、3 个 mock 专用 Playwright 脚本与 README/docs 指引；受影响单测改真实 handler/fetch 桩 |
| 8 （可选）P1b i18n 空壳 | ✅ 已完成 | `3affb2c6` | 见上表 P1b 行；本次仅静态核对（提交存在、`web/src` 无 `@/i18n` import、无 `t("` 残留），**未由本审阅跑前端测试/构建** |

P2 明细（对应 §3 P2 的 1–6 条；代码由 r-ops / r-web 执行，本节只记录状态与落点，核对方式同上）：

| §3 P2 条目 | 原提案 | 实际执行 | 提交 |
|---|---|---|---|
| 1 `notify/` | 移 `integrations/notify/` 或缩编为 webhook+email | **删除**：`notify/` 9 个通道（email/webhook/telegram/slack/teams/feishu/dingtalk/wecom/line）、`server/notifier.go`、`server/notify_*.go`、`db/notification*.go`、8 条 `/api/notify/*` 路由、`system/notify` 页。密钥掩码迁 `server/secret_mask.go`，投递侧发现状态辅助迁 `db/finding_status.go`（587 行） | `92a83f70`、`c8a96d10` |
| 2 `chatbridge/` | 移 `integrations/chatbridge/` | **删除**：`chatbridge/`（Telegram 长轮询、任务命令、远程 Allow/Block 审批按钮）、`server/chatbridge_*.go`、`db/chat_bridges.go`、`db/chat_bridge_approvals.go`、3 条 `/api/chat-bridges*` 路由、`system/chat-bridge` 页、`docs/chat-bridge.md`。`outbound.go` 与 `url_credential.go`（含 3 个测试）**迁为 `internal/textsafe/`**，文本围栏与 URL 凭据掩码行为不变 | `92a83f70`、`c8a96d10` |
| 3 `extension/` | 移 `integrations/browser-extension/` | **删除**：`extension/` 全部（含 4 个 `node --test` 用例）、CI 的 extension 路径过滤与测试步骤、`docs/browser-sessions.md`。`POST /api/traffic/ingest` 与 `/api/traffic/sessions*` **保留**（证据入库面不依赖插件） | `92a83f70` |
| 4 `deploy/`（Helm） | 移 `docker/deploy/` 或删 | **删除** `deploy/helm`（chart + `values.schema.json` + `test/check.sh`/`e2e-k3d.sh`/`chartcheck` + fixtures）、CI 的 helm job 与路径过滤、`sandbox/kube_chart_test.go`、INSTALL/README/docs 引用。**`sandbox/kube.go` 后端保留**——其去留仍属 §5 第 5 项裁决，未随 P2 动 | `92a83f70` |
| 5 `cvss/` | 移出 `plugins/` 或删 | **删除**：`cvss/` 包、`report_finding` 的 `cvss_vector` 入参、finding PATCH 的写入、DTO 的 `cvss_vector`/`cvss_score`/`cvss_rating`、报告与 CSV 的相应列、web 类型。**`findings.cvss_vector` 列与全部旧迁移保留，不新增迁移**：已写过的值留在库里但不再被读取或渲染；severity 仍是权威 | `92a83f70`、`2b039487` |
| 6 ScopeSentry 同步 | 前端 `function/sync` 下线，`server/sync_scopesentry.go` 待确认 | **删除**：`server/sync_scopesentry.go`、5 条 `/api/sync/scopesentry/*` 路由、`function/sync` 页、`db/schema.sql` 中的空占位播种行。**已配置的 ScopeSentry MCP 行保留**，仍当作普通 HTTP MCP server 使用 | `92a83f70`、`c8a96d10` |

> **P2 的数据库与契约立场**：不加迁移、不 drop 表；`chat_bridge*` 与 `notification*` 表连同历史数据留在库里，旧库可直接被新版本打开。`/api/*` 由约 354 条降至约 338 条（−16，全部属 notify/chat-bridges/sync）。
>
> **残余已清（`6c6ea20e`）**：`docker-compose.yml` 的 `ARTEX_NOTIFY_PRIVATE_ENDPOINTS` 透传已在 `92a83f70` 移除；`.env.example` 与 `SECURITY.md` 中的 `ARTEX_NOTIFY_*`/ScopeSentry/extension/Helm 残留、`sandbox/policy_management_test.go` 里的死环境变量已在 `6c6ea20e` 删除。§5 第 8 项因 `extension/` 已删而失效，但"服务端 ingest 默认脱敏"这个诉求本身仍成立（见 §5 注）。

P3 明细（本节只记状态；代码由执行方完成，本审阅只做静态核对）：

| §3 P3 条目 | 提案 | 实际执行 | 提交 |
|---|---|---|---|
| 1 JEPA 全套 | 先抽 `ShapeOf` 再删 | **已删**：`jepa/`、`jepa_service/`、`server/jepa.go`、`GET /api/jepa/status`、`GET /api/tasks/{id}/jepa`、`docker/Dockerfile.jepa`、`docker-compose.jepa.yml`、release 镜像矩阵、`.env.example` 的 `ARTEX_JEPA_*`、docs 与 web 卡片；`ShapeOf`/skeleton 抽为 **`internal/httpfingerprint`**，`traffic/recon.go:289`、`traffic/bash_preempt.go:473` 引用改写、判定行为不变。**保留** `0039_jepa_world_model.sql` 与其表，不加迁移 | `dc1ba1a0` |
| 5 LLM 录制与上下文遥测 | 仅把 `llm_context` 默认关闭 | **删除（比提案更彻底）**：`llm_record` 设置项、`GET/DELETE /api/llm/records*`（4 条读 + 1 条删）、**LLM Recording** 页、`server/llm_context.go` 与 `GET /api/llm/context/summary`、`llmrec` 的原始报文捕获与其 OTLP span；`llmrec` 仅剩计量 wrapper。**保留**：`llm_usage` 账本、`/api/tokens/daily`、`/api/tokens/conversations`、`/api/tokens/usage`、`telemetry/`（`execute_tool {tool}` span）、`llm_records`/`llm_context` 表与迁移；按模型用量迁 `GET /api/tokens/by-model`；旧归档仍流式带 `database/llm_records.ndjson`（`server/task_archives.go:392`、`db/task_archives.go:687`） | `bd84c51b` |
| 2/3/4/6 覆盖率·影响 oracle·实验件·噪声档 | 待定/先默认关 | **未动** | — |
| P3 第二批：全局资产拦截（所有者另行指示） | 资产黑名单原列在 §5 边界/保留项 | **删除全局层**：`/api/asset-intercept/*` 5 路由与 `server/asset_intercept.go` 5 个 handler、web `system/intercept/assets` 页与 `_state` reducer、`web/src/lib/api.ts` 5 个函数与类型、侧栏入口、`db/db.go` 的 `.gov/.edu` 种子、`db/asset_intercept.go` 全局规则 CRUD（`List` 恒空、`CheckAssetsIntercept` 仅 task 级）、`db/turbo.go` 不再读全局表；11 个仍播种全局规则的测试改用 task 级规则或删除仅全局用例。**保留**：`task_intercept_rules` 及编辑器、never 列表、target gate block、egress deny、`db/asset_intercept_match.go` 任务级匹配、`asset_intercept_rules` 表与迁移 `0026` | `696443bd`、`d98825fa`、`ce68e36d` |
| P3 第二批：企业管理（所有者另行指示，属授权模型改动，已获批） | CTF 无"客户"概念；`company_scope` 曾是 `task_scope_egress` 的合法来源之一 | **删除公司管理层**：`db/companies.go` 与 db 公司 CRUD/`company_scope` 读写/`?company` 过滤/`db/asset_dsl.go` 公司谓词/`db/turbo.go` 公司分支/`task_scope`·`tasks.go` 公司关联；`/api/companies*` CRUD、`company_id`/`company_ids` 过滤与 DTO、company gate、company_scope egress 特化路径、chat mention company 类、agent `add_company_scope`/`list_companies` 工具、`insert_assets` 的 `company_id`（`SetAssetStore` 改单参）；MCP `artex_list_companies`、`artex_list_tasks` 的 `company_id` 与 `artex_create_task` 的 `company_ids`（`intercept/target_extract.go` no-target 白名单随之去掉已删 agent 工具）；web company-switcher/company-store/筛选/公司 tab/创建任务公司选择（`company-scope.ts` 去公司化为 `asset-scope.ts`，默认资产 tab 改 `root_domain`，chat mention 9→8）；剩余 db 读路径（`52b681c4`：`db/lessons.go` 课程公司归属、`db/findings.go` 的 `FindingFilter.Company`/`FindingStatsForCompany`、`db/finding_assets.go` 的 `resolveCompany`/`FindingAssetNode.CompanyID`）；benchmark 脚本改走 task scope（`8c0833f0`：`run_bench.py` 建任务后 `POST /api/tasks/{id}/scope`、`xbow_bench.py` 去 `--company-id`、`telemetry.py` 去公司过滤）。**egress 边界**：新增迁移 `0051_company_scope_expand_task_scope.sql` 只把 operator 已批准公司授权对应的 `task_scope_egress` 冻结快照展开为任务 `task_scope` manual 行（domain→`root_domain`、cidr→cidr、`approved_by_operator=true`、`expanded=false`、`source=manual`、幂等 `ON CONFLICT DO NOTHING`；不会把批准后新增的 `company_scope` 也授权）；此后 egress 仅由任务级 operator scope／既有授予路径产生，仍 fail-closed。**保留停写不 drop**：`companies`/`company_scope` 表、`assets.company_id`、`task_scope.company_id`、`task_scope_egress.company_id` 列与全部旧迁移；任务级 operator scope（`AddOperatorScope*`/`TaskEgressGrants`→sandbox egress）、`add_task_scope`、target gate、never 列表、拦截规则、`sandbox/`、`landlock/` 未动 | `d98825fa`、`92b55699`、`4269ef01`、`127f1891`、`52b681c4`、`8c0833f0` |

**验证状态（诚实记录）**：执行期间已用 apt 安装 Go（1.26.12），并完成 `web` 依赖安装。P0/P1 的独立 verifier 结论为 PASS-with-notes（无真实回归）。P1b/P2 的 web 验证：单测 640/640、`tsc --noEmit`、`biome check`、`npm run build:static` 通过；`bash -n scripts/verify.sh`、`scripts/test-verify.sh` 通过，CI YAML 合法，残留 grep 清零。P2 首次整体验证（HEAD `92a83f70`）报 **FAIL**：3 处编译错误（`server/server.go:3801` 未用 `from`、`db/finding_severity_case_test.go` 两处 `DeleteFinding` 返回值写法、`db/secrets_test.go` 未用 import），已由 `a968321c` 修复；随后 `server/browser_proxy_test.go` 的 `findingCols`/假数据列数未随 `findingSelectCols` 更新（`b230dc62`、`0c69c034`、`88195a1c`），最终按 `GetFindingContext`=22+1(`report`)=23 列对齐并复验：`TestBrowserPolicyDBReadsHonorCancellationAndUnblockProxyClose` 与 `TestBrowserProxyTargetGateDBOpsHonorCancellationAndUnblockClose` 均 **PASS**（`ok ... 0.698s`）。`go build ./...`、`go vet ./...` 通过；提交/安全边界/grep/web/逻辑复核 PASS（`go test ./server` 全量在无 PG 环境仍有 6 个 `*AsRoot` 自检环境性失败，属 go-build 测试二进制 exec 权限问题）。环境限制：无 PostgreSQL（`db`/handoff 的 DSN 测试 skip）、无 Docker；`agent` 的 `TestPyExec*WarnsOnce` 因宿主 Python 3.13 报环境性失败（该包/文件零改动，非回归）；`cmd/artex-egress-proxy` 一次超时（未改动目录，环境性）。P3（JEPA + LLM 录制清除）的独立 verifier 最终 **PASS**：`go build ./...`、`go vet ./...` 通过，`server` 包可编译，`agent` 的 Bedrock 连接测试通过，web 单测 630/630、`tsc --noEmit`、`biome check`、`npm run build:static` 通过；过程中发现并修复两处回归——`4a3e833e`（清除后恢复构建与 Bedrock 连接状态显示）、`647e6d60`（`puct` 测试残留未用 `strconv` import）。环境限制同前：无 PostgreSQL、无 Docker；`agent` 的 `TestPyExec*WarnsOnce` 因宿主 Python 3.13 属环境性失败；`*AsRoot` 自检在无特权执行环境失败（非回归）。**P3 第二批（全局资产拦截 + 企业管理）：verifier2 定向复验最终 PASS**（HEAD `8d0b408c`，无未提交代码改动）。首轮对 `990a50a1..d98825fa` 报 FAIL 的 5 项问题（`db/assets.go` 编译、`db/task_context.go` 未用 import、`enrich` 的 `OriginCompanyID`、`server/target_ban_test.go` 假行、`web/scripts/auth.test.mjs` 的 HAR company 断言）已由 `8d0b408c` 修复并确认全部消失、无新问题。复验证据：`d98825fa..HEAD` 的提交与说明相符（`127f1891` MCP、`8c0833f0` scripts、`52b681c4` db 读路径、`8d0b408c` 修复、文档 `a662db8f`/`a43106c7`）；`go build ./...`、`go vet ./...` exit 0；`go test ./server -run 'TestPuctPaths|TestBanInPlay' -count=1` 通过；`node --test web/scripts/auth.test.mjs` 46/46 通过（早期 web 曾 627 过/1 败，即该 HAR 断言，已修）；残留 grep 归零——`/api/companies`、`artex_list_companies`、`company_ids`、`OriginCompanyID`、`CreateAssetInterceptRule` 仅在 docs 或测试的 `assertNotIn` 断言里，`company_scope`/`kind='company'` 仅在 schema、旧迁移、`0051` 与注释中，`web/scripts/dreamer-settings-browser.py`/`dreamer-facts-browser.py` 的 mock `'company_ids': []` 无害。限制（如实）：环境无 PostgreSQL、无 Docker，迁移 `0051_company_scope_expand_task_scope.sql` **未在真实 PG 上实跑**；全量 web `tsc`/`build:static` 仅首轮验证通过（`tsc` 需先重建 `.next/types`）；`agent` 的 `TestPyExec`（宿主 Python 3.13）、`*AsRoot` 执行权限、`cmd/artex-egress-proxy` 超时属环境性失败。**compose 收敛为单文件与 `egress-guard` 移除（`3c63789e`）：verifier3 延迟验证最终 PASS**（只读，HEAD `3c63789e`）。证据：提交审计 `git show 3c63789e` 为 42 文件、只删批准清单（6 个 overlay、`egress-guard/`、`server/egress_guard_export.go`(+test)、`cmd/artex` 两个测试），无越界删除；根目录只剩 `docker-compose.yml`，服务为 `postgres`/`artex`/`artex-runner`/`artex-worker`(build-only)/`artex-egress-proxy`(build-only)/`ghidra`(profile `ghidra`)，网络 `default: {}`/`runner-net`/`egress-net`/`capture-net`(internal)/`ghidra-internal`(internal) 均在顶层声明；`artex-runner` 只挂 `runner-net`、`egress-net`（无服务挂载），`capture-net` internal，与 `3c63789e^` 对比**未放宽**；`ghidra` 保留 digest/`read_only`/tmpfs/`cap_drop`/`pids_limit`/`mem_limit`/`cpus`/healthcheck/logging/restart，不接入 `default`/`egress-net`；`ARTEX_GHIDRA_URL` 默认空，无 `depends_on` 指向 `ghidra`；代码/脚本/CI/测试中残留 grep 0 命中；`ghidra.FromEnv()` 空 URL 不注册 ghidra 工具、profile 关闭时 `artex` 正常，`server/isolation.go` 仅删 `EGRESS_MODE` 警告、保留其它安全启动警告；`go build ./...`、`go vet ./...`、`go test ./sandbox -run TestCompose`、`./ghidra`、`./server -run TestSecurityStartupWarnings`、`cmd/artex` 编译、`bash -n install.sh scripts/backup.sh`、`gofmt` 均通过。环境限制（如实）：本机无 docker/podman、无 PyYAML，`docker compose config` 与 compose 渲染用例（ghidra profile 关闭分支）被跳过，属静态/解析自测；无 PostgreSQL/Docker，未实际运行容器。**移除宿主 `docker.sock` 与 compose 内 runner 沙箱（`3eefc317`）：verifier4 延迟验证最终 PASS**（HEAD `3eefc317`，另含注释清理 `37474ee3`）。证据：compose 只有 `postgres`/`artex`/`ghidra`(profile `ghidra`)，网络 `default: {}` + `ghidra-internal`(internal)，卷 `pgdata`/`ghidra-data`，无 `docker.sock`/`ARTEX_DOCKER_SOCK`/runner/worker/egress-proxy/`runner-net`/`egress-net`/`capture-net`/`ARTEX_RUNNER_TOKEN`/`ARTEX_CAPTURE_*` 残留；`artex` 默认 `ARTEX_SANDBOX=off`、`depends_on` 仅 postgres，加固/端口/卷保留，`ghidra` 不在 `default`，`ARTEX_GHIDRA_URL` 默认空；`bash -n install.sh update.sh scripts/verify.sh` 通过，被删脚本不再被引用；`go build ./...`、`go vet ./...` 通过，`go test ./sandbox -run TestCompose`、`./ghidra`、`./server -run TestSecurityStartupWarnings`、`./agent -run TestExpgraphSwitch` 通过，`gofmt` 清；新增回归断言 `assertNoEngineSocket`/`TestComposeSandboxConfigBoundary`/`TestComposeIgnoresDockerSockOverride` 依赖 docker CLI（本机 SKIP），不依赖 docker 的 `TestComposePanelNetworkBoundary` 通过；`sandbox/types.go:449` 代码默认仍 `required`（fail-closed），`server/sandbox.go:64` 有 SANDBOX IS OFF 警告，agent 走本地执行路径；`cmd/artex-runner` 仍存在但只被 `release.yml`/`Dockerfile.runner` 构建，compose/脚本不再启动它。限制：本机无 docker/podman（渲染用例 SKIP，未实际运行容器）；单容器模式无 per-task worker/egress-proxy 隔离（需 `ARTEX_SANDBOX=required` + 自备 runner）。**sandbox 运行时与 runner 服务整体删除（`389c82d6`）：verifier5 延迟验证最终 PASS**（HEAD `389c82d6`，文档 `7669aa02`）。证据：`389c82d6` 改 275 文件（`+1041/−68088`），166 个删除全属 sandbox/runner/proxy/kube/worker/测试，无越界；`sandbox/` 只剩 `policy`/`never`/`validate`/`types`/`adb*` 与 compose 断言测试；cmd 仅删 5 个，docker 删 4 个并新增 `Dockerfile.android`。残留 grep 归零（代码/脚本/CI/env/compose），仅合理注释/回归断言（`AGENTS.md`、`db/schema.sql`、landlock 注释、`.gitignore`、`agent/filetools.go`、`sandbox/sandbox_test.go`）。安全 diff：intercept 仅注释；`sandbox/never.go` 的 `DefaultProxyDeniedCIDRs` 与原 `kube.go:226` 逐项一致；`policy`/`validate` 仅删未用/exec 专用字段；`network_access`/`path_access` 改为 fail-closed 报错；`target_egress_grant`/target gate/`task_scope_egress`/auth 未改；scope/path-scope 审批端点仍在；uid 10001 受限执行、egress policy/scope dial/recording proxy 保留。`go build ./...`、`go vet ./...`、`gofmt -l`、`bash -n` 通过；`go test ./sandbox ./intercept ./traffic ./ghidra` ok；db 编译 ok；agent 仅 `TestPyExec*WarnsOnce`（宿主 Python 3.13 环境性）、server 仅 6 个 `*AsRoot` 环境失败（`-skip AsRoot` 全过）。遗留（notes，如实标注）：① `docker/Dockerfile.android` 未被 `release.yml`/CI/compose 引用，根 `Dockerfile` 未安装 adb/platform-tools/frida（旧 worker 有），单容器镜像暂缺 Android 工具链；② 过时命名/文案：`sandbox/types.go:44` 的 `ProxyName`、`agent/cancelcause.go:34`、`server/mcp_sandbox.go:13`。环境限制：无 docker/PG，`*AsRoot` 与 Python 3.13 属环境性失败。**P3 剩余研究/实验件删除（`fd4da760`）：提交说明记录作者自测**（`go build ./...`、`go vet ./...`、`gofmt -l`、`go test -run '^$' ./...` 通过；定向 `traffic`/`db`/`cmd` 通过；`agent` 仅 `TestPyExec*WarnsOnce`、`server` 仅 6 个 `*AsRoot` 属环境性；web `tsc --noEmit` 通过、biome 0 error、`run-tests` 620/620）；**verifier6 延迟验证最终 PASS**（HEAD `fd4da760`；后续修复 `9dcc2793`、`f393ff35`）。证据：`fd4da760` 共 302 文件，未删除或改动安全文件（`db/task_scope_egress.go`、`db/target_pins.go`、`sandbox/never.go`、`sandbox/policy.go`、`server/auth.go`、`agent/network_access.go`、`agent/path_access.go` 均不在 diff）；target gate/块规则/pinned dial 保留于 `server/target_probe.go`；`Proxy-Authorization` 剥离保留 `traffic/proxy_hooks.go:26`；impact oracle 属质量门非授权边界；egress deny、`task_scope_egress` fail-closed、scope 审批、认证、LLM 用量计量均未削弱。`go build ./...`、`go vet ./...`、`go test -run '^$' ./...`、`gofmt -l .` 退出 0；`traffic`/`db`/`cmd/...` 全过；`agent` 仅 `TestPyExec*WarnsOnce`（宿主 Python 3.13 环境性）、`server` 仅 6 个 `*AsRoot`（环境性）；`bash -n` 0；web `tsc` 0、biome 0 error、`run-tests` 620 pass。逻辑：`task_mode` 仅 goal/ctf 一致（`db/task_mode.go:44`）；MCP 已不暴露 `task_mode`；report、negation 核心、工具注册表、路由无悬空。`9dcc2793` 修复 verifier6 遗留：benchmark 脚本去掉对已删 `/outcome`、`/coverage`、`/coverage/frontier`、`/coverage-graph` 的调用；`agent/worker.go` 等提示改为保留工具；新增 `server/target_probe_test.go`（不依赖 PG/网络，覆盖 block/CIDR/域名/pinned/错误 URL 拒绝与 fail-closed）；删死注释与无消费者的 `/api/tasks/{id}/asset-refs` 端点；`f393ff35` 更新 `skills/finding-evidence`、`skills/greybox-source` 与 `scripts/benchmark/README.md`。限制：无 PostgreSQL/Docker，未跑真实 DB/容器集成；`*AsRoot` 与 Python 3.13 属环境性失败；`target_probe` 测试未覆盖需要 interceptor/真实 DB 的 `CheckPinnedURL` 深层拨号。遗留（按现状）：`intercept/runtime_egress.go` 的 `WithRuntimeEgress`/`AbortSandboxUnavailable` sandbox 死路径仍未动（待所有者拍板）；skills/android 技能仍提 `record_coverage`/frontier 未改。CHANGELOG 的 Unreleased 已同步记录 P0/P1/P1b/P2/P3、compose 收敛、sandbox 删除与 P3 研究件删除条目。

---

## 1. 量化基线

| 指标 | 当前值 | 备注 |
|---|---|---|
| 受版本控制文件 | 3073 | `git ls-files` |
| 工作树体积 | 49 MB（不含 `.git`；含 `.git` 约 98 MB） | `du -sh --exclude=.git .` |
| 首轮统计源码行 | 约 90 万行（.go/.ts/.tsx/.js/.py/.sh 等，含测试） | 最大：server 178k、agent 165k、db 98k、traffic 94k、web 83k |
| `/api/*` 路由 | 约 354 条运行时 pattern（345 个单次注册 + 1 个 3×3 循环；[`server/server.go:1278`](../server/server.go) `apiRoutes`） | 文档写 ~270，P0 已改为 ~354 |
| 顶层目录 | 40+ | 见 CODEMAP §2 |

候选目录体量（`du -sh` / 文件数 / 首轮行数为近似）：

| 候选 | 文件 | 约行数 | 体积 | 处置 | 阶段 |
|---|---:|---:|---:|---|---|
| `screenshots/` | 13 | — | 3.0 MB | 移 `docs/images/` 或删（同步 README） | P1 |
| `docker-compose.bench.yml` | 1 | — | — | **删**（引用 git-ignored 的 `Dockerfile.bench`/`bench/`） | P1 |
| `docs/examples/artex.service`、`docs/local-systemd-deployment.md` | 2 | — | — | 删（P2 遗留） | P1 |
| `internal/clihelp`（双语串） | 2 | — | — | 英文化或删（P2 尾巴） | P1 |
| `internal/vedascatalog` | 2 | — | — | 删（企业漏洞目录，仅 `cmd/artex/main.go` 一处引用） | P1 |
| `scripts/` 杂项 4 项 | — | — | — | `posture_check.py`、`assessment_waf_check.py`、`docker-memory-lab.sh`、`submission_review/` 移出或删 | P1 |
| `skills/` 企业向 6 项 | 6 目录 | — | — | `ad-network-audit`、`cloud-k8s-audit`、`gsc-sast`、`scopesentry`、`ai-app-security`、`edr-bypass-re` 移出或删 | P1 |
| `web/src/lib/mock/*` + `NEXT_PUBLIC_MOCK` | — | — | — | 删演示模式（会绕过登录），同步测试 | P1 |
| `web/src/i18n/index.ts` + `t()` 调用点 | 100+ | — | — | 可选 P1b：替换为字面量、删空壳 | P1b |
| `notify/` | 48 | 11.8k | 524 KB | 移 `integrations/notify`，或仅留 webhook+email | P2 |
| `chatbridge/` | 13 | 3.1k | 140 KB | 移 `integrations/chatbridge` | P2 |
| `extension/` | 8 | 3.6k 源码 + 5.2k 测试 | 360 KB | 移 `integrations/browser-extension` | P2/P4 |
| `deploy/`（Helm） | 23 | 2.3k | 364 KB | Docker-only 下移 `docker/deploy/` 或删；联动 CI helm job | P2 |
| `cvss/` | 2 | 351 | 20 KB | 移出或删（`report` 依赖须同步） | P2 |
| `report/` | 13 | 3.6k | 164 KB | **保留**（md-zip/PoC 证据导出有用），仅降级/隐藏 report_state | — |
| `jepa/` + `jepa_service/` | 26+19 | 5.6k+3.2k | 560 KB | 删（先解耦 `ShapeOf`）；连带 compose/Dockerfile/release 矩阵/env/docs/server/db | P3 |
| 覆盖率与前沿套件（agent `coverage*.go`/`frontier_gate.go`/`discovery_gate.go`、server `coverage_frontier.go`、db coverage_*） | — | agent ~2.5k 实现 + 测试 | — | CTF 模式下已关/已摘工具；默认后删实现与测试 | P3 |
| 影响 oracle（agent `impact_oracle.go` 624 + `impact_judges.go` 1,111 + `impact_race.go` + `negation_audit.go` 507） | — | ~2.2k 实现 | — | 简化或删（产品决策） | P3 |
| 实验件（`dreamer*.go` 675、`noa*.go` 571、`tournament.go` 155、`toolrag.go` 225、puct、RSI lessons、triage/outcome 等 + server 对应） | — | ~5k+ | — | 先默认关，再移 `plugins/research` 或删 | P3 |
| `intercept/stateful_guard*` | — | ~10k | — | **只在 CTF 模式已关**（文档:31）；是否删代码另议，默认不动 | 裁决/可选 |
| `android/` + `cmd/artex-adb*` + `cmd/artex-android-surface` + `sandbox/adb_*.go`/`rea/` + skills + docs | 10 + 4 cmd | 7.5k | 276 KB | P3 → `plugins/android/`（非纯移动，见 §4 P4） | P4 |
| `ghidra/` | 3 | 1.0k | 44 KB | P3 → `plugins/ghidra/` | P4 |
| `binaryintel/` | 16 | 8.2k | 320 KB | P3 → `plugins/`（待议） | P4 |
| `codegraph/` | 71 | 42.8k | 1.5 MB | P3 → `plugins/`（待议）；`codegraph/gitobj` + `diff*.go` 可评估删 | P4 |
| `sourceintel/` | 29 | 16.1k | — | **不移动**；先把共享脱敏/遮罩拆 `internal/`（见 §4 P4 前置） | P4 前置 |
| `egress-guard/` + `docker-compose.egress.yml` | 12 | 1.3k | 112 KB | 与 per-task 代理重叠；**已删除（`3c63789e`），属边界裁决第 4 项** | §6 |
| `sandbox/kube.go` + `kube_client.go` + `deploy/helm` | — | ~2.7k + 2.3k | — | Docker-only 定位下移出/删 → **边界裁决** | §6/P4 |
| `archivestore/` | 6 | 1.6k（375 实现 + 1210 测试） | 76 KB | P4 保留；优化拆 S3 子包/构建 tag、去 aws-sdk 主链依赖 | P5（需点头） |
| `hardening/` | 4 | 193 | 28 KB | 保留但默认不播种；仅留"读密钥/proc/DSN=deny"一条可选 | — |
| `sidequestion/`、`telemetry/`、`knowledge/`、`enrich/`、`mcphttp/`、`openapi/` | — | — | — | 保留（`telemetry` 默认 off） | — |

> 覆盖 300 个左右文件、约 7.4 MB 的候选目录；其中 P4 多数是**移动**，真正删除的是 P1/P2/P3 与 P4 的 `gitobj`/`diff*` 子集（预计约 2–4 万行含测试）。

---

## 2. 红线与总原则

1. **安全边界不动**：scope、target gate、egress、sandbox/landlock、intercept 强规则、认证、密钥、证据链的判定与默认值一律不因瘦身而改；"CTF 方便"不是豁免理由。触及这些的（§6）只列提案，等所有者批准。
2. **不删安全件**（后 `389c82d6` 随 sandbox 一次性删除的部分见 §0.5）：`sandbox_shell.go`（4,637 行 shell AST 走查器）、`evidence/`、`wire/`、`oob/`、`sandbox/policy.go`、`landlock/`、runner 鉴权与 env 黑名单、kill switch 等最该保留。
3. **先关后删、先解耦后搬**：实验件先用既有开关默认关并观察，再删代码；`ShapeOf`/`sourceintel` 共享函数等先解耦再移。
4. **一次提交一个逻辑变更**（Conventional Commits）；纯移动单独提交，不与功能/文档混提；新变更记 CHANGELOG Unreleased。
5. **每阶段可独立回退**；DB 表先保留不 drop（避免破坏旧库与归档恢复）；旧 env/旧配置不要静默改语义。
6. **验收先行**：每阶段写清"改前基线 → 改后对比"，安全测试必须全过。

---

## 3. 分阶段路线

### P0 基线（1 天，不改产品行为） — ✅ 已执行（`32fb6ca9`、`9a646386`）

- 记录基线：`git ls-files` 数、`du`、`go list ./...`、路由数（约 354）、工具种子清单（`agent/toolcatalog.go:89 BuiltinToolSeeds`）、`skills/` 列表、`go test ./...` 结果（按包）、`scripts/verify.sh` 结果。
- 补文档：`docs/ARCHITECTURE.md` 的 Package map 补 `archivestore`、`cvss`、`telemetry`、`chatbridge`、`internal/*`；`docs/ctf-mode.md` 与代码实际分支对齐（agent 侧 `agent/ctf_mode.go`，server 侧 `server/ctf_mode.go` + engine/stagnation/conversations）。
- 加保护性测试：断言 Public 路由集合恰为 7 条（`/api/auth/status|init|login|change-password|logout`、`/api/health`、`/api/ready`）；把"安全边界文件列表"记入验收清单，便于 diff 审计。
- 产出"路由簇 → UI 页面 → 是否 CTF 需要"清单（以 02-server 笔记 §2/§4 为底稿），作为 P2/P4 前端下线的验收基线。

### P1 零风险清理（1–2 天，纯删/移文档、死配置、演示件；不改运行逻辑） — ✅ 已执行（`458158b7`、`63b705e5`、`19e57dcb`、`d1938241`、`ce2f1165`、`3edd0136`），P1b 亦已执行（`3affb2c6`）

1. 删 `docker-compose.bench.yml`（引用 git-ignored 文件，fresh clone 无法运行）。
2. `screenshots/` → `docs/images/` 或删（同步 README 引用；物理体积 -3.0 MB）。
3. 删 `docs/examples/artex.service`、`docs/local-systemd-deployment.md`（P2 遗留）。
4. `internal/clihelp` 英文化（或随双语串一起删，改 `cmd/artex/main.go` 引用）。
5. 删 `internal/vedascatalog`（仅 `cmd/artex/main.go` 一处引用）；删 `scripts/posture_check.py`、`scripts/assessment_waf_check.py`、`scripts/docker-memory-lab.sh`、`scripts/submission_review/`（先 grep 确认无引用；`scripts/verify.sh` 的 shellcheck 清单同步）。
6. `skills/` 移出/删 6 个企业向技能：`ad-network-audit`、`cloud-k8s-audit`、`gsc-sast`、`scopesentry`、`ai-app-security`、`edr-bypass-re`（纯数据目录；同步 docs 列表）。
7. 删 `web/src/lib/mock/*` 与 `NEXT_PUBLIC_MOCK` 演示模式（`next.config.mjs:36` 等），清理相关测试；生产构建不再存在绕过登录的演示路径。
8. （可选 P1b）i18n 空壳清理：`web/src/i18n/index.ts` 的 27 行 `t()` 占位与全站 100+ import → 批量换字面量，删除 `AppDirectionProvider` 的 direction 依赖；纯机械 diff，单独提交、必过前端构建与导航测试。**✅ 已执行（`3affb2c6`）**：实际改动 129 个文件，`t()` 字面量/带参/动态三类分别还原为字符串、模板字符串与表达式，`intlLocale` 固定 `"en-US"`，direction 固定 `ltr`，theme 预设生成器同步；可见英文文案未变。
- **验收**：`go build ./...`、`go test ./...`（受影响包）、`cd web && npm run build:static`、`scripts/verify.sh`；`grep` 无残留引用；前端页面导航不破。

### P2 运营/企业外围移出（2–4 天，整目录移动 + 引用改写） — ✅ 已执行（`92a83f70`、`c8a96d10`、`2b039487`；**方式改为删除**，见 §0.5 P2 明细）

1. `notify/` → `integrations/notify/`（或缩编为 webhook + email 两通道）；同步 `server/notifier.go`、`server/notify_*.go`、10 处 import；前端 `system/notify` 页下线。**✅ 按"删除"执行**（所有者选择整块删，不建 `integrations/`）。
2. `chatbridge/` → `integrations/chatbridge/`；同步 `server/chatbridge_*.go`、8 处 import；前端 `system/chat-bridge` 页下线。**✅ 按"删除"执行**，仅 `outbound.go`/`url_credential.go` 迁为 `internal/textsafe/`。
3. `extension/` → `integrations/browser-extension/`（PLAN P3）；联动 README、`docs/browser-sessions.md`、CI `ci.yml:602` 的 `node --test "extension/test/*.test.mjs"` 路径。**✅ 按"删除"执行**（`docs/browser-sessions.md` 一并删；ingest 路由保留）。
4. `deploy/` → `docker/deploy/` 或删（Docker-only；联动 `ci.yml` 的 helm job 与路径过滤、`deploy/helm/test/check.sh`/`e2e-k3d.sh`）。K8s 后端 `sandbox/kube.go` 归 §6 边界裁决，暂不随 P2 删。**✅ 删除 chart 与测试；`sandbox/kube.go` 如期保留**（仍待 §5 第 5 项裁决）。
5. `cvss/` → `plugins/` 或删（`report/` 若引用则同步改；`report` 本体保留）。**✅ 删除评分链路**；`report/` 本体保留，且**不加迁移**、`findings.cvss_vector` 列留库。
6. 前端 `function/sync`（ScopeSentry）页面与对应文件一并下线，或明确标为可选（需确认 `server/sync_scopesentry.go` 去留；不涉及 egress 判定，不属红线）。**✅ 后端+路由+页+占位播种全删**；已配置的 MCP 行保留。
- **验收**：`go list ./...` 无悬空；受影响浏览器构建通过；核心 API 契约不变；无任何边界文件 diff。
- 预估移出约 94 文件、约 2.6 万行（含测试）。

### P3 研究/实验件与核心包内非 CTF 能力（3–5 天，先默认关再删） — ✅ 已执行（研究/实验/覆盖/噪声层均已清除）：`dc1ba1a0`（JEPA）、`bd84c51b`（LLM 录制/上下文遥测）、`696443bd`/`d98825fa`/`92b55699`/`4269ef01`/`ce68e36d`（全局资产拦截与企业管理）、`389c82d6`（sandbox 运行时）、`fd4da760`（覆盖率/前沿、影响 oracle、dreamer/noa/puct/toolrag/tournament/triage/RSI lessons、噪声/节流档与 A 类残留），详见 §0.5 明细

> 前置：`docs/ctf-mode.md` 表明 CTF 任务已经关掉下列多数节奏门；本阶段删的是**常驻实现与测试**，不改 CTF 现有行为。删任何一块前先建"`agent/*_test.go` → 功能簇"映射（agent 测试 299 文件、56% 行数，且测试名与实现名不同）。

1. **JEPA 全套（先解耦再删）** — ✅ 已执行（`dc1ba1a0`，见 §0.5 P3 明细）：
   - 先把 `jepa.ShapeOf`（及 `shape.go`/`sketch.go`/`cells.go`/`canon.go`）抽成独立内部包（或至少在 `traffic`/`wire`/`server` 改引用），被 `traffic/causal.go:294`、`traffic/bash_preempt.go:473`、`traffic/recon.go:289`、`wire/attack_v2.go:103`、`server/stagnation.go:271` 复用；
   - 再删 `jepa/`、`jepa_service/`、`docker/Dockerfile.jepa`、`docker-compose.jepa.yml`、`server/jepa.go`（481L）、`db/jepa.go`、`release.yml:196` 的 jepa 镜像矩阵、`.env.example:153-175` 的 `ARTEX_JEPA_*`、`docs/jepa.md`、`/api/jepa/*` 路由与前端相关字段；DB 表先保留（或新迁移 drop，需另议）。
2. **覆盖率/前沿套件**：`agent/coverage*.go`（1,282L）、`agent/frontier_gate.go`（989L）、`agent/discovery_gate.go`（281L）、`agent/tools_insert.go:625/:734` 工具、`server/coverage_frontier.go`、`db/coverage_*.go` 与两个 coverage 工具（`DropCoverageTools` 已按 mode 过滤）。先确认非 CTF 任务的默认行为可接受，再删实现与测试。 — ✅ 已执行（`fd4da760`）：套件、4 条 coverage 路由与 handler、报告 Coverage/Residual 段、8 个 ingest 的 coverage seed、web coverage/frontier 页与卡、MCP coverage/frontier 工具全部删除。
3. **影响 oracle**：`agent/impact_oracle.go`(624)、`impact_judges.go`(1,111)、`impact_race.go`、`negation_audit.go`(507) → 降为 `goal_gate.go` 单条判定或删（产品决策项，需你确认）。 — ✅ 已执行（`fd4da760`）：三件套删除；`record_finding` 不再 refuse/doubt；`clean_room_replay` 去 `ImpactShown` 前置/确认判定（保留回放+quote/baseline 校验）；`negation_audit` 保留核心、去 frontier 计数。
4. **实验件**：`agent/dreamer*.go`(675)、`noa*.go`(571)、`tournament.go`(155)、`toolrag.go`(225)、`puct.go`、`db/lessons.go`+`rsi_*`、`server/dreamer*`/`puct`/`tournament`/`lessons`/`triage`/`task_outcome` → 先默认关（多已 opt-in/默认关）观察，再移 `plugins/research/` 或删。 — ✅ 已执行（`fd4da760`）：全部删除（含 web dreamer 组件/设置与 `web/scripts/dreamer-*.py`、tool-rag 定制服务）；旧表/旧迁移保留停写、不 DROP；LLM `llm_usage` 计量未变。
5. **`llm_context` 默认关闭**（非边界：仅尺寸遥测；代码保留；`llm_usage` 必留）。— ✅ 已执行且超出提案范围（`bd84c51b`）：连 `llm_records` 原始录制一并删除，`llm_context` 实现移除，`llm_usage` 与 `/api/tokens/*` 保留。
6. **噪声/节流类（`traffic/pace.go`、`stagnation.go`、`target_health.go`、`target_ban.go`、`bash_preempt.go`、`egress/`）**：CTF 模式已关其中多数；本轮**不删**，只在示例/默认配置文档里提供"CTF 档"说明。 — ✅ 已执行（`fd4da760`）：删除 `traffic/{pace,stagnation,target_health,target_ban,bash_preempt,latency_oracle}.go` 与 `server/{stagnation,target_ban,target_health_probe}.go` 及测试；必要能力迁入 `traffic/{body_diff,proxy_hooks,bash_calls}.go`、`server/{host_signals,traffic_links,target_probe}.go`（Bash 调用归属/token/hints、`Proxy-Authorization` 剥离/TLS 校验拒绝、pinned 门控/块规则/egress 拨号器保留；抢占移除）；`egress/` 整体保留（仅噪声工具）。
- **验收**：CTF e2e 任务（创建 → intent → 工具 → 流量 → finding → 证据绑定 → `prove_goal`）通过；`intercept/`、`guard/`、`sandbox/`、`landlock/`、`server` 认证相关测试全过；`git diff` 中不得出现边界判定文件的行为改动。
- 预估删 1.5–2.5 万行（含测试），具体随"覆盖率/影响 oracle/实验件"取舍浮动。

### P4 场景件 P3 归置（移动为主，3–5 天；需所有者先定布局名 `plugins/` vs `integrations/`） — ⛔ 未开始

**前置解耦（纯结构、不改行为）**：
- `sourceintel` 的共享函数先抽到 `internal/redact`（或 `internal/sourceutil`）：`RedactSecrets`、`Mask`、`BoundSnippet`、`LanguageOf`、`SkipDir` 被 `notify/`、`server/clean_room_replay.go`、`evidence/poc_bundle.go`、`openapi/`、`agent/probe_*.go`、`codegraph`、`binaryintel`、`agent/code_tools.go` 引用；否则移动 `codegraph`/`binaryintel` 会形成"插件依赖根"的反向布局。
- 决定 `sourceintel` 去留：建议保留在根（它是共享库），或拆出共享函数后随 `codegraph` 一起进 `plugins/`。

**移动清单（各为独立提交，纯移动 + import/路径改写）**：
1. `ghidra/` → `plugins/ghidra/`（联动 `agent/tools_ghidra.go` import、`docker-compose.yml` 的 `ghidra` profile 服务、docs；原 `docker-compose.ghidra.yml` 已于 `3c63789e` 折入主文件）。
2. `android/` → `plugins/android/`，一揽子：
   - 目录本身 + `cmd/artex-adb`、`artex-adb-broker`、`artex-adb-relay`、`artex-android-surface`；
   - `sandbox/adb_allow.go`、`sandbox/adbfilter.go`、`sandbox/adbproto.go`、`sandbox/rea/`（连同相关测试）；
   - `skills/android-surface`、`skills/android-device`、`docs/android.md`、`Dockerfile.worker` 相关段；
   - `agent/android_ingest_tool.go`、`binaryintel/strings.go` 的 `IsThirdPartySDKHost` 引用、`db/android_frontier.go` 与 coverage 的 `android_apk` profile。
   - **保持 `agent/` 为扁平包、工具文件留作薄封装**，只改 import 路径——避免被迫做"agent 按簇拆子包"的大重构；若要把场景工具也迁出 agent，请单独立项。
3. `binaryintel/` → `plugins/binaryintel/`；`codegraph/` → `plugins/codegraph/`（先完成前置解耦）；可评估删 `codegraph/gitobj`、`codegraph/diff*.go`（CTF 单题价值最低）。
4. `extension/`、`notify/`、`chatbridge/`、`deploy/helm` 若 P2 未移，在此一并归位。
5. 更新根 `Dockerfile` 暂留根（compose `build.context: .` 依赖，移动须同步 `sandbox/dockerfile_pins_test.go` 与 release/ci）；联动 `release.yml` 构建矩阵/上下文、`.github/workflows/ci.yml` 路径过滤、`scripts/verify.sh` shellcheck 清单、README/INSTALL/docs 互链、`.env.example` 注释。
- **验收**：`go build ./...`、`go test ./...`（受影响包）、镜像构建、CTF e2e；`git diff` 只有路径/import/文档变更（无行为改动）；`docker-compose.yml` 可正常 `up`。
- 预估搬迁约 120 文件 / 约 6 万行（不减少代码量）。

### P5 `archivestore/` 优化（P4 独立项，需所有者明确点头） — ⛔ 未开始

- 现状：`archivestore/s3.go` 375 行实现 + 1,210 行测试（测试:实现≈3:1）；默认 `ARTEX_ARCHIVE_STORAGE=local` 时本包零参与；实现严格（HTTPS-only、强制 SSE、上传后全量回读验 SHA-256、版本钉死）但带来 `aws-sdk-go-v2` 全家桶依赖与上传双倍流量。
- **方案 A（推荐）**：把 S3 后端拆到子包 `archivestore/s3` 或 `-tags s3archive` 构建 tag，主链路移除 `aws-sdk-go-v2`（`go.mod` 5 条依赖）；`server/task_archive_remote*.go` 改在 tag 下编译或抽走后端接口；保留 local 归档、`task_archives` 表与 `cmd/artex-archive-check`（仅 S3 构建时编入）。
- **方案 B（保守）**：保留 S3，只把回读校验改为可选（默认服务端 checksum），降低双倍流量；不动依赖。
- 波及：`server/task_archive_remote*.go`（含测试）、12 个 `ARTEX_ARCHIVE_S3_*` compose/env 注释、`go.mod/go.sum`、`docs/task-archive-storage.md`、`cmd/artex-archive-check`、`CHANGELOG` Unreleased。
- **不删归档功能**（P4 已定保留）；不删本地路径与表。

---

## 4. 联动与验收 checklist（每个阶段都过一遍）

- **构建**：`go build ./...`；`cd web && npm run build:static`；必要时 `./build.sh`。
- **测试**：`go test ./...`（至少受影响包）；`scripts/verify.sh`；前端单测；`extension` 的 `node --test`（若保留）。
- **安全回归（必过、不得改期望）**：`intercept/`、`guard/`、`sandbox/`、`landlock/`、`server` 认证/路由/审批、`evidence/` 相关测试；`git diff` 审计"无边界默认值改动"（除 §6 获批项）。
- **契约对比**：路由清单（约 354 条 → 删减项逐条列出）、工具种子清单、/api 与前端页面引用、compose 服务与镜像矩阵。
- **引用清理**：`grep` 确认被删目录/符号的引用归零；docs 互链、README 截图链接、CI 路径过滤。
- **发布联动**：`.github/workflows/release.yml` GHCR 矩阵、`.env.example`、`docker-compose*.yml`、`scripts/verify.sh` shellcheck 清单、`sandbox/dockerfile_pins_test.go`。
- **文档联动**：`docs/ARCHITECTURE.md`、`docs/PLAN-ctf-focus.md`（勾选完成项）、`CHANGELOG.md` Unreleased。

---

## 5. 需所有者裁决的边界相关项（**不**随瘦身自动执行）

| # | 事项 | 现状 | 提案（均需批准） |
|---|---|---|---|
| 1 | Turbo 自动升 scope | `db/turbo.go:265` 自动把新资产升为 `approved_by_operator=true`，仅被 never 列表拦 | CTF 默认关 Turbo，或只允许 public IP 自动升批准 |
| 2 | Landlock 默认强度 | 默认 `enforce`：内核不支持时只警告并继续；`required` 才 fail closed（`sandbox/landlock_policy.go`） | 改默认 `required`（加强方向，仍需批准） |
| 3 | target gate 默认 | 默认关闭（`guard/guard.go:199-202`），仅 `scope.Enabled()` 时生效 | 是否在 CTF 默认显式打开（每题一审批） |
| 4 | `egress-guard/` + `docker-compose.egress.yml` | 主机级 netfilter 出口方案，与 per-task 代理语义重叠、更弱 | **✅ 已执行（`3c63789e`，所有者批准）**：`egress-guard/`、`docker-compose.egress.yml`、`server/egress_guard_export.go`(+test)、`-export-egress-guard-scope`、`EGRESS_MODE` 警告等一并删除；`ARTEX_EGRESS_NET` 保留；per-task 代理/target gate/sandbox 边界未变 |
| 5 | K8s 后端 | `sandbox/kube.go`+`kube_client.go`（约 2.7k 行）与 `deploy/helm` 和 Docker-only 定位冲突 | 移出/删除（属 sandbox 实现面） |
| 6 | `ARTEX_CTF_STRICT` | 是 `ARTEX_GATE_CONSTANT_STRICT` 的别名（"更严格"），与 `TaskModeCTF` 同名异义 | 消歧或退役别名 |
| 7 | `llm_records` 明文 | 开启后 prompt/工具结果明文入 PG（不在 `secretColumns`） | 加密或默认更短保留 |
| 8 | 插件 `redactHeaders` 默认关 | 插件默认把明文 Cookie/Authorization 流量写 SQLite | **已失效（`92a83f70`）**：`extension/` 整体删除，该开关与其本地 SQLite 不复存在。诉求的另一半——服务端 `POST /api/traffic/ingest` 默认脱敏——仍成立，若要推进按新条目重新提案（属边界改动，需批准） |
| 9 | legacy token 分支 | `legacyTokenOK`/`auth.legacy_tokens_*` 仅为旧部署保留 | 直接删除整条分支（认证逻辑） |
| 10 | `ARTEX_WORKER_KVM` | 默认 off；开启会把 `/dev/kvm` 交 worker（widen sandbox） | 明确不进入 CTF 默认配置/文档醒目提示 |
| 11 | `stateful guard` 代码去留 | 约 1 万行；CTF 任务已由 `docs/ctf-mode.md:31` 关闭租约 | 仅"CTF 默认关"已具备；是否彻底删代码另行评估，不建议本轮动 |

> 另外，`archivestore` 的 S3 精简（§3 P5）虽非授权模型改动，但波及依赖与发布，也需所有者点头后执行。
>
> 另：宿主 `docker.sock` 挂载与 compose 内 runner 沙箱已由所有者决定移除（`3eefc317`），随后所有者指示把 sandbox 运行时整体删除（`389c82d6`，见 §0.5）：不再有 `ARTEX_SANDBOX*` 开关、runner/worker/egress-proxy 或"自备 runner 恢复 per-task 隔离"的路径；保留 target gate、egress deny、`task_scope_egress` fail-closed、operator scope 审批、never、intercept、`landlock/`（仅策略模型）、`path_access`/`task_path_scope`、认证与密钥。§5 第 2 项（Landlock 默认强度）、第 5 项（K8s 后端）、第 10 项（`ARTEX_WORKER_KVM`）因而失去对象、不再适用。

---

## 6. 不建议动 / 容易被误删的部分

- **CTF 主链**：`agent/` 核心循环与工具、`db/` 双图与锚点、`traffic/` 录制、`evidence/`、`intercept/` target gate/argv、`guard/`、`sandbox/`、`landlock/`、`server/` 认证与审批、`wire/`、`oob/`、`web/` 核心页面。
- **`agent/sandbox_shell.go`（4,637 行）**：手写 shell AST 走查器（heredoc/续行/brace/`env -S`/`find -exec`）兜 `rm -rf /`，是安全件，**不是可精简的场景代码**，建议保留并补 fuzz。
- **`sourceintel`**：不能整体搬走（全局脱敏/遮罩依赖）。
- **`report/`**：CTF 交题/writeup 仍可能需要 md-zip 导出；只降级其"企业报告态"字段，不删模块。
- **`hardening/`、`telemetry/`、`sidequestion/`、`mcphttp/`、`openapi/`、`knowledge/`、`enrich/`**：成本低或默认关，保留；`enrich` 的 DNS 直出面板是独立出口边界，改前先评估。
- **测试**：删实现时配套删测试前必须先建映射；不要用删除测试来"让构建通过"。

---

## 7. 风险与回退

- 每个阶段/每个逻辑变更独立提交；单 commit 可 `git revert`。
- DB：不 drop 表、不改旧迁移（checksum 受校验）；新增行为走新迁移。
- 兼容：旧 env 变量/旧 compose overlay 删除时在 CHANGELOG 与 `.env.example` 注明；旧库 `archive_path`/`s3://` 数据保持可读。
- 前端与后端联动下线（Notify/Chat Bridge/Sync/ScopeSentry 页面与后端路由同轮，避免 404 孤儿页面）。
- 发布矩阵与 CI 是最大联动盲区（`release.yml` 的 5 镜像矩阵、`ci.yml` 的 helm/extension/node 步骤、`scripts/verify.sh` 的 shellcheck 清单）。
- 文档漂移已在 CODEMAP §7 记录；每阶段结束更新 `docs/ARCHITECTURE.md` 与 `docs/PLAN-ctf-focus.md`。

---

## 8. 待你确认的事项（下一步）

1. **执行范围**：是先做 P0+P1（零风险），还是 P1+P2 一起？P3 需你明确说"开始"；P4 需先定布局名（`plugins/` vs `integrations/`）。
2. **布局命名**：`plugins/`、`plugins/<name>/`、`integrations/` 三者的边界（PLAN 开放问题 3）。
3. **P3 取舍**：影响 oracle 与实验件是"移出到 plugins/research"还是"直接删"？`codegraph/gitobj`+`diff*.go` 是否删？
4. **§5 边界裁决项**（1–11）请逐项拍板；未拍板的保持现状不动。
5. **瘦身目标**：只收敛功能面，还是也要显著减少源码行数（后者需要动 `stateful_guard` 等约 1 万行与测试组织，风险与评审成本更高）。

# 审阅笔记 01 · `agent/`

> 只读审阅。范围：`/data/ARTEX-CTF/agent/`。方法：结构统计 + 包注释 + 核心文件抽样 + 跨目录 import/调用点核对。
> 引用形如 `agent/worker.go:788`。所有行号基于当前工作树（未做任何修改）。

---

## 1. 一句话总述

`agent/` 是系统的**智能体层**：把 norma SDK（`agentcore`/`harness`/`llm`/`tool`）接到 ARTEX 的双图存储上，实现 planner（生成 intent）、worker（执行单个 intent 并写回）、mainagent（人机接口）三类 LLM 循环，以及它们能看到的全部领域工具、预算/防污染/证据校验闸门和 sandbox/egress 强制点。

### 与任务书不符的三点事实（先说清楚）

| 任务书说法 | 实际情况 |
|---|---|
| "465 个文件、约 165k 行、摸清子目录结构" | **没有子目录**。164 个非测试 `.go` + 299 个 `_test.go` + `testdata/`（仅 1 个 `nmap-task-proxy.xml`），全部是扁平的 `package agent`。164,372 行里**只有 71,831 行是实现，92,541 行（56%）是测试**。 |
| "反污染守卫（budget.go、antipoll.go、agentic_guards、adversarial_gate）" | `budget.go`、`antipoll.go` 确实存在。**`agentic_guards.go` 与 `adversarial_gate.go` 不存在**，只有同名测试 `agent/agentic_guards_test.go`、`agent/adversarial_gate_seed_test.go`。前者是 goal_gate/prove_goal/add_hint 行为的测试集合名；后者只测"prompt 种子必须携带 adversarial gate 文案"（`agent/promptcatalog.go`），adversarial 提示是**纯 prompt 层**，没有 Go 实现文件。 |
| "工具注册与工具实现（bash、http…）" | agent/ **不实现** Bash 与文件工具的主体，它们来自 SDK（`actool.DefaultTools()`），agent 只做**封装与限制**：`confinedFileTool`（`agent/filetools.go:121`）、`withWebFetch`（`agent/webfetch.go:32`）、沙箱内 shell（`agent/sandbox_shell.go`）。 |

---

## 2. 功能簇 → 作用表

因为只有一个包，按文件名前缀聚成功能簇。行数为该簇**非测试**代码行数。

| 簇 | 文件数 | 行数 | 占比 | 大致作用 | CTF 核心？ |
|---|---:|---:|---:|---|---|
| **装配与工具注册** `assembly.go`/`toolcatalog.go`/`tools*.go`/`wiretools.go`/`filetools*.go`/`grep*.go`/`py_exec*.go`/`webfetch.go`/`toolrag.go`/`prompt*.go`/`data_envelope.go`/`untrusted_*.go`/`deferred*.go`/`cut_calls.go`/`http_precheck.go`/`bash_preempt.go` | 38 | 14,941 | 20.8% | 把工具组装成每个 agent 的可见工具表；DB 可覆盖描述/默认值但 handler 永远在代码层；文件工具的工作目录封禁；不可信内容信封 | **是**（核心机制） |
| **双图写回与知识推导** `fact_scope.go`/`attack_state.go`/`chain_perceptor.go`/`expgraph_planner.go`/`coverage*.go`/`finding_*.go`/`debrief.go`/`compaction.go`/`coldgraph.go`/`reassessment.go`/`auto_checkpoint.go`/`checkpoint_redaction.go`/`capability*.go`/`puct.go`/`hypothesis.go` | 29 | 12,697 | 17.7% | record_fact / report_finding / insert_assets 写两张图；再由纯 Go 代码算出攻击态、能力链、覆盖率账本、盲区；上下文冷压缩 | **混合**：fact/finding/attack_state/chain 是；coverage/puct 偏企业 |
| **闸门与守卫** `gate_constant.go`/`frontier_gate.go`/`discovery_gate.go`/`goal_gate.go`/`antipoll.go`/`failloop.go`/`impact_judges.go`/`impact_oracle.go`/`impact_race.go`/`negation_audit.go`/`proof_state.go`/`decoy_evidence.go`/`platform_voice.go`/`observation_blindspots.go`/`noise_profile.go` | 20 | 9,060 | 12.6% | 反幻觉/反空转的确定性判定：重复答案、轮询循环、失败循环、覆盖率盲区、发现充分性、影响是否成立、结论是否过度泛化 | **混合**：antipoll/failloop/goal_gate 有用；coverage/impact/discovery 门偏企业合规 |
| **核心循环** `planner*.go`/`worker*.go`/`mainagent.go`/`goals.go`/`chat.go`/`session*.go`/`capture.go`/`taskclock.go`/`wrapup.go`/`constraints.go`/`runinfo.go`/`cancelcause.go` | 29 | 8,126 | 11.3% | 三个 agent 的 prompt 组装、事件驱动规划轮、单 intent 执行、目标分解、人类对话；预算与 settle 收尾 | **是** |
| **sandbox / egress / 审批** `sandbox.go`/`sandbox_shell.go`/`sandbox_proxy.go`/`network_access.go`/`path_access.go`/`egress_denials.go`/`host_budget.go` | 7 | 7,714 | 10.7% | 容器内执行、egress 代理 dial、Landlock 文件授权、外连主机申报与审批、tmux 交互 shell + `rm -rf /` 兜底 | **是（红线所在）** |
| **认证与协议探针** `auth_matrix.go`/`auth_matrix_sessions.go`/`auth_select.go`/`probe_*.go`/`variant_sweep.go`/`triage.go` | 11 | 6,782 | 9.4% | AuthMatrix 越权矩阵重放；GraphQL/JWT/OIDC 协议校验器；请求变体扫描；决策模型分流 | **是**（IDOR/鉴权/JWT 是 CTF 高频） |
| **扫描器与制品摄取** `bbot_ingest*.go`/`scan_ingest*.go`/`android_ingest_tool.go`/`binary_ingest_tool.go`/`source_ingest_tool.go`/`openapi_ingest_tool.go`/`code_tools*.go` | 12 | 6,491 | 9.0% | 把 nmap/bbot/apk/ELF/源码/OpenAPI 的**离线文件**确定性地解析成资产与事实 | **部分**：scan/bbot/source/openapi/code 有用；android/binary 属场景件 |
| **Provider 与上下文机制** `provider.go`/`bedrock_gateway.go`/`openai_*.go`/`llm_timeout.go`/`noa*.go`/`dreamer*.go`/`tournament.go`/`passive_signals.go`/`ctf_mode.go`/`compaction.go` | 16 | 5,588 | 7.8% | LLM provider 配置与兼容、Bedrock 网关适配、实验性上下文压缩（NOA）、记忆固化原型、多分支竞标、被动流量信号、**CTF 模式开关** | **混合**：provider/ctf_mode 是；bedrock/dreamer/noa/tournament 是可选件 |
| 其他 `budget.go`(910)/`poc_repair.go`(787)/`spill.go`(156)/`intent_context.go`(69)/`auto_scope_reason.go`(48) | 5 | 1,970 | 2.7% | 层级预算、PoC 失败修复、超大输出落盘 | **是** |

---

## 3. 关键入口与核心类型

### 3.1 装配入口（谁把这堆东西拼起来）

- **`agent/assembly.go:66` `AugmentTools(ctx, agentKey, base)`** —— 唯一的工具装配出口。顺序：基础工具 → `ToolAugment` 钩子加 skill/MCP（`assembly.go:40`）→ `ToolResolve` 让 DB `tools` 表做最终过滤与描述覆盖（`toolcatalog.go:135`）→ `filterRunTools` → 延迟工具化 → `findingWorkflowTools` → DNSLog 政策文案 → 最后每个工具套 `guardPanic`（`assembly.go:117`）。注释明确：**DB 只能改"文案和默认值"，handler 永远在代码层**。
- **`agent/toolcatalog.go:89` `BuiltinToolSeeds()`** —— 把 worker/planner/mainagent/goals/auto/pentest 各自的工具表摊平成 seed 记录，server 启动时幂等写入 `tools` 表。`defaultUnbound`（`toolcatalog.go:83`）让 `goal_met` 入册但**默认不绑给任何 agent**。
- **`agent/session.go:22` `newSession(opts)`** —— 全系统每个 Norma session 的唯一构造点。

### 3.2 三个 agent 的循环入口

| 角色 | 入口 | 说明 |
|---|---|---|
| planner | **`agent/planner.go:31` `Planner`**；驱动入口 **`agent/planner_progress.go:111` `Plan()`**；单轮实现 **`agent/planner.go:802` `planOnce()`** | 事件驱动（非定时器循环）。每次资产/探索图变化被 debounce 后唤醒，读触发事件 → 判断目标 → 发 0..N 个 intent。`Plan` 外面包了进度观测、重试与角色钩子（`planner_progress.go:120`）。 |
| worker | **`agent/worker.go:78` `Worker`**；**`worker.go:776` `Execute()`** / **`worker.go:788` `execute()`** | 领一个 intent 跑到底。`execute` 是全仓最重要的一段：从 793-1046 行依次完成 ToolSet 装配、CTF 模式、gate_constant 严格度、流量证据校验器、RunInfo 注入、失败环守卫、gate hooks、工具装配、system prompt 静态/动态分段、覆盖前沿、预算钳制、settlement 收尾、会话 id、noa。 |
| mainagent | **`agent/mainagent.go:21` `MainAgent`**；**`mainagent.go:116` `Chat()`** | 人类接口。无 shell/文件/HTTP 工具，只做观察 + 转向（`add_hint`/`add_intent`/`steer_work`/`set_goals`/`set_constraints`）。 |
| goals | **`agent/goals.go:129` `DecomposeGoalsWithProvider()`** | 把用户输入拆成"最终要达成的结果"，强制走结构化 `set_goals` 工具调用，否则 `ErrGoalDecompositionContract`（`goals.go:80`）。 |
| 通用对话 | `agent/chat.go:31` `ChatAgent` | 任务无关的 chat 运行器（含可选 guard）。 |
| 执行公共层 | `agent/capture.go:30` `captureRun()` / `:58` `captureRunSession()` | 所有 agent 共享：驱动一轮到结束，把流式增量合并成 `db.Activity` 步骤 emit 出去。 |

### 3.3 工具与状态核心类型

- **`agent/tools.go:156` `ToolSet`** —— 领域工具的唯一持有者，以 `NewToolSet(ts *db.ExplorationStore, worker string)`（`tools.go:305`）构造，靠大量 `SetXxx` 注入外部能力（FindingRecorder、AssetStore、proxy、StatefulGuard、coverage、notify…）。
- 三个角色工具表：**`tools.go:4512` `PlannerTools()`**、**`tools_insert.go:884` `WorkerTools()`**、**`tools_insert.go:948` `MainAgentTools()`**；并集 `tools_insert.go:982` `AllDomainTools()` 供 Auto/custom agent 复用。
- 写回三件套：`record_fact`（`tools.go:3749`）、`report_finding`（`tools.go:3011`）、`insert_assets`（`tools_insert.go:229`）；读三件套：`graph_overview`（`tools.go:538`）、`node_detail`（`tools.go:1989`）、`list_findings`/`list_facts`。
- 目标判定：`prove_goal`（`tools.go:2693`）、`goal_met`（`tools.go:2926`）、纯 Go 证据审查 `goal_gate.go:83` `validateGoalProof`。
- 预算：**`agent/budget.go:51` `Budget`** / **`:326` `BudgetLedger`**，层级 task → intent → planner round；`BudgetsFromEnv()`（`budget.go:284`）读 `ARTEX_TASK/INTENT_BUDGET_{TOKENS,TURNS,COST,USD}`，**默认全关**。
- 攻击态：**`agent/attack_state.go:98` `ToolSet.attackState()`** —— 每主机的开放服务/已证明访问/已存账号/跳板关系，**每次从能力账本重算，无模型参与**。
- 认证矩阵：**`agent/auth_matrix.go:130` `authMatrixTool()`**（工具名 `AuthMatrix`，常量见 `auth_matrix.go:17-26`：≤24 endpoint、≤3 身份、≤64 请求、≤4 写操作、4 分钟）。
- 沙箱：**`agent/sandbox.go:79` `SandboxExecutor`**、**`:641` `SandboxRequired()`**、**`:765` `ExecInSandbox()`**、**`:653` `SandboxRunInfo`**。
- 派生规划器（**不调模型**）：`agent/expgraph_planner.go:19` 起注释说明它找"缺一个前置条件的能力链"，`agent/chain_perceptor.go:96` `UnlockedChain`（引用 CHECKMATE, arXiv:2512.11143）。

---

## 4. 与其他模块的交互

### 4.1 依赖方向（已核对，无环）

`agent/` 引用的 artex 内部包（按 import 文件数）：

```
db 214 · intercept 54 · traffic 47 · sandbox 40 · sourceintel 17 · wire 16
evidence 10 · llmpolicy 8 · egress 8 · llmrec 7 · guard 7 · landlock 6
codegraph 5 · android 5 · sidequestion 4 · openapi 2 · knowledge 2
enrich 2 · binaryintel 2 · ghidra 1 · cvss 1 · internal/{testnet,dataenvelope} 1 · codegraph/gitobj 1
```

反向：`db / intercept / traffic / sandbox / wire / evidence / guard / landlock / sourceintel / llmpolicy / egress` **没有一个 import `artex/agent`**（含测试目录，逐个验证）。分层干净：agent 是上层，不回调下层的入口。

`archivestore/` **完全不被 agent 引用**（0 处）——归档与 agent 核心无关，其耦合在 `server/`。这条与 PLAN P4"archivestore 单独优化"的判断一致。

### 4.2 谁调用 agent

唯一的生产调用者是 **`server/`**（`cmd/artex` 只用 `agent.AbortShutdown` / `agent.UntrustedBoundaryEnabled` / `agent.AbortReason` 三个符号做启动快照与关停）。被引用最多的符号：

```
SetSandboxExecutor 82 · Config 82 · RunInfo 76 · SandboxRunInfo 54 · WithSandboxRunInfo 52
Worker 47 · Planner 45 · SandboxExecutor 38 · WithRunInfo 37 · CurrentSandboxExecutor 35
ToolResolve 30 · NewToolSet 26 · WriteCounts 16 · BudgetLedger 17 · SandboxRequired 25 …
```

**交互形态是函数调用 + 依赖注入，不是 HTTP/WebSocket。** server 通过一组 `Set*` 钩子把能力注入 agent：

- `agent.SetToolAugment`（`assembly.go:50`）← server 接 PG `agent_visibility` 表，交出可见 skill/MCP；
- `agent.SetToolResolve`（`toolcatalog.go:144`）← server 按 `tools` 表过滤/覆盖；
- `agent.SetSandboxExecutor`（`sandbox.go:631`）← server 交出容器 runner；
- `SetFindingRecorder`（`finding_recorder.go:52`）← server 交出证据原子写；
- `Engine.SetAgentResolver`（`server/engine.go:1310`）返回 `(*agent.Planner, *agent.Worker)`。

真正的运行循环在 **`server/engine.go`**：`runWorkerStep`（`engine.go:2246`）→ `runIntent`（`engine.go:2350`）→ `worker.Execute(...)`（`engine.go:2475`）；planner 由 `planner.Plan(...)`（server 内 2 处）在图变化 debounce 后唤醒。agent 侧不控制任务生命周期、不 claim/写 intent 状态。

### 4.3 数据流

```
LLM Provider ──(provider.go / llmpolicy / llmrec)── agent 循环
                                                     │
   db.AssetStore（全局资产图，跨任务共享）◄── insert_assets / ingest_* / add_company_scope
   db.ExplorationStore（每任务探索图）   ◄── record_fact / report_finding / add_intent
                                              / prove_goal / set_goals / record_coverage
   traffic.*（MITM 录制流量）            ◄── WireRecorder：RawHTTP/RaceHTTP/AuthMatrix/probe_*
                                              证据 exchange id ──► prove_goal 与 coverage 校验
   sandbox.* / landlock.*                ◄── ExecInSandbox、egress dial、path grant
   intercept.*                            ◄── TargetScope、StatefulTargetGuard、PinnedDialer、RedirectCheck
```

写回是**单向的**：agent 只通过 `db` 包写图；server 读图并驱动下一步。`ToolSet.Writes()`（`tools.go:273/291`）返回 `WriteCounts`，engine 用它判断这轮是否真的改了图（从而决定是否再唤醒 planner）。

---

## 5. 安全边界要点（AGENTS.md 红线现状）

> 以下每一条都是**现状描述**，不是改动建议。任何改动需所有者批准。

### 5.1 scope / target gate

1. **`agent/network_access.go:52` `networkAccess()` / `:78` `declareNetworkAccess()`** —— 外连主机**申报**工具，不是授权工具。强制链：`SandboxRequired()`（`:116`）不满足直接拒绝；`CurrentSandboxRunInfo` 必须匹配当前 taskID（`:120`）；`sandbox.NewEgressPolicy` 用任务的 ScopeDomains/ScopeCIDRs 判定；`sandbox.IsNeverAllowedIP`（`:141`）是 runner 硬拒，即便操作员批准也无效；`db.MatchAssetInterceptRules`（`:146`）是操作员 block 规则；都不命中才 `store.AddAgentScope(..., "agent")` 落一条**待批准**记录（`:186`），返回 `approval_pending` 并告诉模型批准入口在"Task → Overview → Test scope"。工具描述与错误文案反复强调"改理由/拼写/IP/别名/端口/工具/代理都不构成绕过"。
2. **`agent/webfetch.go:20-31`** —— WebFetch 每一跳都过 `intercept.RedirectCheck`，每一个连接过 `intercept.PinnedDialer`；只要配了显式代理 / target gate 开着 / `ARTEX_SANDBOX=required`，**direct retry 关闭**（`disableDirect`，`:39`、`:46`），宁可失败也不绕过代理。ctx 带 target scope 时无 scope **绝不连接**。
3. **`agent/wiretools.go:784 / 878 / 970 / 1134`** —— `RawHTTP` 每次调用前 `intercept.CheckStatefulTool(ctx, "RawHTTP", input, "", "")`；`:375` 用 `guard.TargetBlockMessage(res)` 把拦截转成人话。`:506/537` 识别 `intercept.IsTargetBlocked`。
4. **`agent/auth_matrix.go:596`** —— AuthMatrix 的重放同样过 `CheckStatefulTool`（lease）。
5. **`agent/stateful lease`** —— `tools.go:4545` `lease_status` 与 `tools.go:4589` `wait_for_lease` 只是**观测与等待**，真正的每主机互斥在 `intercept.StatefulTargetGuard`（`tools.go:322` 注入，`tools.go:4569` 读 `StatefulGuardEnabled()`）。
6. **`agent/http_precheck.go:11-18`（机制说明）** —— 占位符/无 scheme/`<TARGET>` 的 HTTP 调用在**任何其它 hook 之前**被拒（`:31` `PreToolUse`），因此"不消耗审批、不占 lease、不发请求"。注意它刻意区分：同样的字符在 path/query 里可能是 payload（`{{7*7}}`），所以只在 host 内全文检查、在 path 只检查已知占位名。
7. **`agent/cve_lookup.go:120/203/236/254`** —— 出网查 CVE 也走 `SandboxRequired()` 分支与代理，`:254` 把 `proxyconnect tcp: Forbidden` 识别为策略拦截而非网络故障。

### 5.2 sandbox / landlock / 文件边界

8. **`agent/sandbox.go:641` `SandboxRequired()`**（源自 `ARTEX_SANDBOX`）与 **`:765` `ExecInSandbox()`** —— 所有 agent 侧命令执行出口。`:653` `SandboxRunInfo` 携带 taskID/scope/规则，`:697` `WithSandboxRunInfo` 注入；`:707` `CurrentSandboxRunInfo` 拿不到就失败关闭。
9. **`agent/sandbox.go:76` `sandboxNeverUndiscoveredReason`** + `:115 UpdateNeverCIDRs` / `:136 NeverPrefixes` / `:498-630` 前缀发现 —— runner 基础设施硬拒网段；发现未完成时**整体 fail closed**。
10. **`agent/sandbox.go:401/409` `SandboxTaskDial{,Pinned}`** —— Go 侧所有 TCP 连接经 `artex-egress-<id>` 面板代理，带 token 与 `X-Artex-Pinned-IP`（面板已批准的精确 IP）；注释与实现明确：**策略拒绝、DNS 失败、上游错误、ctx 取消一律不重试**，只有 token 轮换/容器替换才刷新重试一次，外加 ≤1s 的启动就绪退避。
11. **`agent/path_access.go:43` `pathAccess()` / `:131` `declarePathAccess()`** —— 文件系统访问申报。工具定义来自 `landlock.PathAccessToolDefinition()`（`:48`），注释解释理由：**定义与内核实际执行的策略同源，不会漂移**。`path_access.go:58-64` 只有 `row.Approved()` 才转成 Landlock 规则；`:152` `landlock.ValidateGrantPath`，`:146` 只允许 read/write。文档注释（`:38-42`）说明：合法请求先过平台的 LLM fallback judge，allow 立即成 grant，**其它一切结果（ask/deny/judge 关闭或不可用）都保持 pending 等操作员**；只有批准的行进入 worker 的 Landlock 策略。`path_access.go:242` `info.ReviewPathAccess(ctx, "path_access", canonical)`。
12. **`agent/filetools.go:50` `defaultTools(base)` / `:121` `confinedFileTool` / `:220` `openWorkRoot`（基于 `os.Root`）/ `:289` `refuseOutsidePath` / `:422` `checkOpened`** —— Read/Write/Edit/LS/Grep 被限制在 run 目录内；拒绝 `..`、**每一级 symlink（含内部软链）**、非普通文件、**硬链接文件**；`:206` 单次读上限 32 MiB；`:82` `confinedGrepDescription` 明确 `/workspace/.artex-mcp-output` 仍然拒绝。`filetools_identity{,_linux,_other}.go` 做 uid/身份层面复核。
13. **`agent/sandbox_shell.go:109-125` `SandboxShellSessionTools()`** —— tmux 交互 shell（`shell_open/send/read/close/list`）**默认关闭**，需 `ARTEX_SANDBOX_INTERACTIVE_SHELL`（`:35`）显式开启；注释说明与 SDK 版差异：每次调用都在 worker 容器内（uid 10001、只读 rootfs、每任务网络与 egress 代理），沙箱不在场就 fail closed（`:142` `sandboxShellContext`）。
14. **`agent/sandbox_shell.go` 的体量用途** —— 该文件 4,637 行的绝大部分是一个基于 `mvdan.cc/sh/v3/syntax` 的**完整 shell AST 走查器**，用来在 tmux 按键层面识别灾难性 `rm`：`:263 sandboxShellHasCatastrophicRm`、`:536 walkStmts`、`:770 walkWord`、`:1274 evalFindExecForRm`、`:1735 expandWordBraces`、`:3900 sandboxShellMatchesCatastrophic`、**`:3912 sandboxShellFloor`**。它必须模拟续行、heredoc、注释、`env -S`、`command`/`bash -c` 包裹（`:1404/:1477/:1526/:1579`），因此极难缩。**这是安全件，不是场景件。**
15. **LLM 侧的 SSRF 防线：`agent/bedrock_gateway.go:73` `validateBedrockGateway`** —— 强制 HTTPS base URL（仅 localhost 允许 http）、禁止 userinfo/query/fragment、必须有 bearer token；`:38-52` 把 `_`/`.` 折叠成 `-` 后比对，**拒 17 个保留 header 的别名写法**（`authorization`、`proxy-authorization`、`x-api-key`、`cookie`…），并拒重复 header；`:100-104` RoundTrip 校验路径只能是 `<base>/v1/messages`，注释明确"**从不改变目标主机**"。

### 5.3 证据与结论的强制点（不是网络边界，但决定"能不能算数"）

16. **`agent/finding_recorder.go:11` `FindingRecorder`** —— 注释："agents never synthesize or copy evidence bodies themselves. Its implementation owns the atomic write." 证据落盘在 host 侧。`:38 TrafficCaptureChecker` / `:46 TaskTrafficCaptureChecker` 让 `prove_goal` 与 `record_coverage` 能验证 traffic_ref 是否真实存在且属于本任务，**缺失/未验证/legacy 来源一律 fail closed**（工具文案见 `tools.go:2694`）。
17. **`agent/goal_gate.go`** —— `:21 capabilityGoalRe`（含 `getshell`/`privilege escalation`/`flag`/`credentials`）、`:78 capabilityOutput = \buid=\d+\(|\bflag\{`、`:83 validateGoalProof`、`:93 capabilityGoalRefusal`。即：**"低危 finding"或"什么都没找到"的结论不能关闭一个能力型目标**。这是纯代码判定，无模型。
18. **审批门**：`network_access`（主机）、`path_access`（文件）都在 DB 里留 pending 行等操作员；`server/ask_operator.go` 是另一条操作员问答通道。agent 侧的 `budget.go:747 BudgetWrapupBlocks` / `:756 PlannerWrapupBlocks` 在预算耗尽时**屏蔽 `Bash`/`py_exec`/`WebFetch`/`web_search`/`add_task_scope`/`add_company_scope` 等**（清单见 `budget.go:759-760`），只留写回。
19. **SDK 权限层是刻意关闭的：`agent/worker.go:955 PermissionMode: permission.ModeBypass`。** 也就是说 Norma 自带的逐工具人工批准被旁路，**全部边界由 ARTEX 自己的 hooks / 工具 / egress 代理实现**。这是理解本仓库安全模型的关键事实，任何"顺手开回 SDK 权限"的想法都会造成双重语义。
20. **prompt 注入边界**：`agent/untrusted_prompt.go:5-9`（代码所有的注入尾巴**追加在可编辑 prompt 正文之后**，因此 DB 覆盖或旧种子都无法删除它）、`agent/data_envelope.go:30`（来自目标/agent 的文本按字段包络，标注可信度）、`agent/untrusted_boundary.go`（`ARTEX_UNTRUSTED_BOUNDARY`，默认开，见 `worker.go:985-986`）、`agent/bbot_ingest.go:17-22`（**只读 typed 字段**，`data`/`data_json` 里的 FINDING 描述是第三方写的文本，可能带指令）。
21. **密钥**：`agent/tools_creds.go:1`（每任务测试账号记录）、`agent/checkpoint_redaction.go` + `agent/auto_checkpoint.go:38`（checkpoint 文本按同一规则脱敏）、`agent/auth_matrix.go:44`（"Its credentials never leave Go"）、`agent/wiretools.go:393/:423`（`guard.CheckWireLogins` 防爆破锁号）、`settleWrapUpPrompt`（`worker.go:204`）明令"never copy literal secrets into the checkpoint"。

---

## 6. CTF 视角

### 6.1 已经在为 CTF 做的东西（比预期多）

- **`agent/ctf_mode.go`（仅 57 行）** 与 **`db.TaskModeCTF = "ctf"`（`db/coverage_frontier.go:23`）** 已经存在并由 `server/engine.go:1533/2401/2964`、`server/server.go:2646` 注入。注释（`ctf_mode.go:16-18`）明确它**只关**：完整性门（frontier gate）、gate_constant 严格判定、"fact 没有 finding"的阻断、reporter agent 自动跑；并且明确声明"**不改变任何 scope、egress、credential、sandbox 规则**"。`db/tasks.go:323/351` 在 ctf 模式下把 `coverageEnabled` 关掉、`quietMode` 关掉。
- **`agent/goal_gate.go:78` 的 `flag\{` 与 `uid=\d+\(`** —— flag 抓取被当作一等能力证据，这正好是 CTF 的判定语义。
- 直接有用（无需改）：`chain_perceptor.go` / `expgraph_planner.go`（能力链与"缺一个前置条件"的推导——CTF 提权链的核心）、`attack_state.go`（无模型重算攻击态）、`auth_matrix.go`（IDOR/BOLA/越权矩阵）、`probe_jwt.go`/`probe_oidc.go`/`probe_graphql.go`、`wiretools.go` 的 RawHTTP/RaceHTTP（desync 与竞态是 CTF 高频且 curl 测不出）、`antipoll.go`/`failloop.go`/`gate_constant.go`（防空转烧预算）、`budget.go`/`host_budget.go`、`debrief.go`/`dead_ends.go`（负结论结构化）、`auto_checkpoint.go`（续跑）、`poc_repair.go`、`source_ingest_tool.go`/`code_tools*.go`/`variant_sweep.go`（源码题/灰盒）、`scan_ingest*`/`bbot_ingest*`、`openapi_ingest_tool.go`。

### 6.2 属企业渗透/合规场景、可考虑精简或移出

| 对象 | 位置 | 判断 |
|---|---|---|
| 覆盖率账本全套 | `coverage*.go`(1,282L) + `frontier_gate.go`(989L) + `discovery_gate.go`(281L) + `tools_insert.go:625/:734` | **CTF 不需要"测没测全"**，只需要"拿到 flag"。且 `db/tasks.go:323` 在 ctf 模式已经关掉，`tools.go:356 DropCoverageTools` 已经能摘工具。是**最干净的一刀**：机制已预留开关，删的是常驻代码。 |
| 公司/资产归属 | `tools_insert.go:565 add_company_scope`、`:827 list_companies`、`AssetStore.Companies()` | 企业资产归属与主体推断，CTF 无对应概念。 |
| 影响 oracle 三件套 | `impact_oracle.go`(624L)、`impact_judges.go`(1,111L)、`impact_race.go`、`negation_audit.go`(507L) | 面向"报告不得虚报"的合规质控。CTF 有 flag 作为硬真值，可考虑降为 `goal_gate.go` 那一条判定。 |
| `puct.go` / `knowledge_tool.go`(ATT&CK/WSTG/CWE 引用) / `finding_systemic.go` | 各自文件 | 排序与合规映射，报告向。 |
| Android / 二进制摄取 | `android_ingest_tool.go`(1,089L)、`binary_ingest_tool.go`(571L)、`tools_ghidra.go`(632L)、`code_tools*.go` 的矩阵部分 | 与 PLAN P3 要把 `android/`、`ghidra/`、`binaryintel/` 移出对应。**但见 6.3 的阻碍**。 |
| Bedrock 网关 | `bedrock_gateway.go`(998L) | 企业 MaaS 接入件；单用户 CTF fork 若不用 Bedrock 可整块摘除。 |
| Dreamer / NOA / tournament / Tool RAG | `dreamer*.go`(675L)、`noa*.go`(571L)、`tournament.go`(155L)、`toolrag.go`(225L) | 均为实验或可选件（`dreamer.go:16` 自陈"opt-in prototype，**未装进 Engine 与可编辑 agent 目录**"；`toolrag.go:3` "off by default"；`assembly.go:93` 也确认 Tool RAG 默认关）。低使用成本，可保留观察，也可移出。 |

### 6.3 与 `docs/PLAN-ctf-focus.md` 的关系与冲突

- **一致**：P3 说"特定场景目录移出仓库根"。agent/ 对这些目录**确实只有薄封装**（`android` 5 处、`ghidra` 1 处、`binaryintel` 2 处、`codegraph` 6 处 import），逻辑主体在被点名的目录里。
- **冲突（需要所有者决策）**：`agent/` 是**一个扁平 package**，这些场景件与核心循环**没有包边界**，只有文件名约定。于是 `android_ingest_tool.go` 这类文件**无法"移目录"**——移走它需要同时改 `tools_insert.go:904 WorkerTools()`、`toolcatalog.go` 种子、以及 `Worker`/`ToolSet` 上的一串字段与 Set 方法。PLAN P3 的表格只列了顶层目录，**没有覆盖 agent/ 内部这一层耦合**；实际做 P3 时，agent/ 是最重的一块。
- **archivestore（P4）**：agent/ 对 `archivestore/` 的引用是 **0**。P4 说"archivestore 列为需要优化的第一步"——从 agent 侧看它与核心循环无关，优化风险局限于 `server/task_archive_*`。
- **红线遵守**：本次审阅发现 agent/ 里的 CTF 化（`ctf_mode.go`）**严格只动节奏闸门、不动安全边界**，与 AGENTS.md "CTF 实验室不是放宽边界的理由"完全一致。后续任何进一步 CTF 聚焦都应沿用这个模式（新增一个 mode 分支关节奏，而不是改 `network_access`/`path_access`/`sandbox.go` 的判定）。

---

## 7. 疑问与值得深入的点

1. **扁平 package 是最大结构债。** 164 文件 / 71.8k 行 / 0 子包，意味着任何场景件的编译期裁剪都做不到，`go build` 永远带上全部 4,637 行 `sandbox_shell.go`。是否值得先做一次"按簇拆子包"的中性重构（不改行为），再谈 P3 移出？这是 P3 的真实前置成本，PLAN 里没有。
2. **测试占比 56%（92.5k 行）**，且测试文件名与实现文件不同名（如 `agentic_guards_test.go` 对应 `goal_gate.go`+`tools.go`）。删任何一块之前必须先建"测试文件 → 簇"映射表，否则会一次性孤立出大量红测试。这份映射我没有逐文件建。
3. **`ARTEX_CTF_STRICT` 语义可疑**（`gate_constant.go:74/99`）：它是 `ARTEX_GATE_CONSTANT_STRICT` 的**别名**，而且 `gateConstantEnvExplicit()` 用它来决定 turbo 是否覆盖严格度。同时存在任务级 `TaskModeCTF`。**一个"CTF"名字既是"更严格"又是"更宽松"的两种含义**——这是有意的历史别名，还是应当消歧？我没有找到解释这一点的文档（`docs/ctf-mode.md` 未提 `ARTEX_CTF_STRICT`）。
4. **`docs/ctf-mode.md` 列出的关闭项多于 `agent/ctf_mode.go` 实际做的。** 文档提到 `ARTEX_STATEFUL_GUARD`、`ARTEX_BASH_PREEMPT_REPEAT`、stagnation 告警、ban 暂停、`plan_heartbeat_seconds`、reporter agent——这些分支在 `server/`（如 `engine.go:2964`）而不在 agent/。**CTF 模式的实现被切成两半，没有一个共同入口可审计。** 值得整理成一张"ctf 模式关了哪些门、在哪一行"的清单。
5. **`PermissionMode: ModeBypass`（`worker.go:955`）与红线 5.2 的关系**：既然 SDK 批准层被旁路，那么"谁批准了 worker 的一个破坏性 Bash 命令"的答案完全落在 `network_access` / `path_access` / `sandbox_shellFloor` / hooks 上。我没有验证 hooks 是否在所有 agent 种类（Auto、custom agent、pentest solo、chat）里都非 nil —— `worker.go:990` 有 typed-nil 注释，其它 agent 路径值得逐个确认。
6. **`sandbox_shell.go` 的 shell 走查器需要独立安全评审。** 4,637 行里手写了续行/heredoc/brace 展开/`env -S`/`command -v`/`find -exec` 的语义模拟（`:1244 evalEnvSplitForRm`、`:1274 evalFindExecForRm`、`:1301 evalTrailingLauncherArgsForRm`），任何一处漏判就是 `rm -rf /` 兜底失效。它**不该被当作"可精简的场景代码"**，反而是最该保留 + 补 fuzz 的部分。相关：`sandbox_never_test.go`(1,079L)、`sandbox_shell_test.go`(3,041L)。
7. **`chain_perceptor.go`(1,591L) 与 `expgraph_planner.go`(885L) 值得单列深读。** 前者引 CHECKMATE（arXiv:2512.11143）、后者是"缺一个前置条件的能力链"搜索且**完全不调模型**——这大概是本仓库对 CTF 多步提权最有价值的两块确定性逻辑，但我这次只读了注释与入口，没读算法本体。
8. **摄取工具的输出可信度边界**：`bbot_ingest.go:17` 声明只读 typed 字段、自由文本不解析；`android_ingest_tool.go:71` 声明丢弃 userinfo/query/fragment 防凭据进图；`binary_ingest_tool.go:65` 声明"nothing is run"且"out-of-scope hosts 作为第二条 fact，从不自动入 scope"。**这三条承诺是否真的兑现，值得各自的针对性验证**（我没有逐条追到落库点）。

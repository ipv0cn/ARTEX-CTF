# 03b · `traffic/` 与 `intercept/` 审阅笔记（只读）

> 范围：`traffic/`（215 文件，约 94k 行）与 `intercept/`（113 文件，约 48k 行）。
> 方法与约束：只读审阅；未构建、未跑测试、未联网；注释/文档仅作线索，结论以代码为准。

## 1. 一句话总述

`traffic/` 是自定义录制型 MITM 代理与流量存储/分析层（录制→归一化→blob/归档→signal/证据查询→replay/rewrite）；`intercept/` 是工具调用审批门（PreToolUse hook）：规则匹配（regex/argv 前缀）→ LLM 兜底裁判 → target gate（scope/pin/豁免/审批）→ dial 时用 `PinnedDialer`/`RedirectCheck` 复核 scope 并只连已比对地址，另有 stateful guard（变更前基线+租约）与风险评分。

## 2. 子包/功能簇 → 作用表

### 2.1 `intercept/`（113 文件，约 48k 行，非测试约 30 个文件）

| 功能簇 | 代表文件 | 作用 | 机制类型 | 体量(非测试) | CTF 核心 |
|---|---|---|---|---|---|
| 规则引擎与审批生命周期 | `intercept.go`、`persistence.go`、`finding_status.go`、`trace.go` | 按 priority 匹配 allow/ask/deny 规则；创建 pending、等待用户决定/超时、写审计 | 用户态检查 + 审计 | ~2.5k 行 | 核心（审批门） |
| argv 解析与前缀规则 | `argv.go`、`argv_compound.go`、`alwaysallow_denylist.go` | 解析 Bash 命令为简单命令/前缀；deny/ask 规则递归剥离 wrapper 与 `sh -c` payload；allow 规则严格单命令；allow 程序黑名单 | 用户态检查（静态 AST，不走 shell） | ~4.4k 行 | 核心 |
| target gate | `target.go`、`target_gate.go`、`target_extract.go`、`target_command.go`、`target_request.go`、`target_exempt.go`、`target_lookup.go`、`target_prompt.go`、`target_rendered.go`、`target_resolve.go`、`target_dial.go`、`target_redirect.go` | 从调用抽取目标→归一化→block rules/豁免/egress grant/pin 判定→必要时发起按 host 的审批；dial 与 redirect 时二次复核并绑定已解析地址 | 用户态检查 + 审计 | ~8k 行 | 核心 |
| LLM 兜底裁判 | `prompt.go`、`closed_judge.go`、`review_context.go` | 无规则命中时的 LLM 判定（默认 closed-question 8 问，由代码从 yes/no/unknown 推导 allow/ask/deny） | 用户态检查（LLM 分类） | ~0.6k 行 | 可选（CTF 可用） |
| stateful guard（基线 + 变更租约 + mutating 分类） | `stateful_guard.go`、`stateful_guard_curl_config.go`、`stateful_guard_exec_wrapper.go`、`stateful_guard_oneliner.go`、`stateful_guard_script_method.go`、`stateful_guard_launcher.go`、`stateful_guard_lwp.go` | 判定一次 HTTP 调用是否“变更”（mutating）；变更前须有只读基线，且每 (task,host) 同时只允许一个 intent 持租约 | 用户态检查（协作协议） | ~10k 行 | 边缘（多 intent 协作场景；单 agent CTF 价值低） |
| 风险评分 | `risk.go` | 确定性风险分（0–100，low/medium/high）供 UI/审批参考，不参与放行决策 | 审计/展示 | 456 行 | 非核心 |
| runtime egress / sandbox 协同 | `runtime_egress.go`、`sandbox_identity.go`、`direct_hop.go` | 沙箱强制模式下的 egress 代理归属判定、把沙箱已校验的 host 身份带入 gate、平台自有代理/ADB 端点豁免 | 边界对接 | ~0.6k 行 | 边界相关 |
| 其他辅助 | `coordination.go`、`lease_summary_sanitize.go`、`assessment_identification.go`、`deferrable_builtin.go`、`risk.go` 内 `EffectiveCommand` | 协调错误标记、租约摘要脱敏、评估 UA、内置工具名单 | 杂项 | 小 | 低 |

### 2.2 `traffic/`

| 功能簇 | 代表文件 | 作用 | 机制类型 | 体量(非测试) | CTF 核心 |
|---|---|---|---|---|---|
| 代理主体与录制 | `traffic.go`（`Traffic`、`Open`、proxy 装配、`record`/`writeViews`）、`capture.go`、`pace.go`、`request_guard.go`、`ca.go`/`cakey_unix.go`/`cakey_other.go`、`encoding.go`、`proxy_log_quiet.go` | 内嵌 go-mitmproxy 代理（默认 MITM 所有主机）；认证路由（sandbox capture marker、task 归属、panel/pin 腿）、剥离 Proxy-Authorization、噪声节流、拒绝 TRACE/TRACK 与多 Host 请求、MITM CA 生成与私钥权限锁定 | 内核（网络代理） | ~4k 行 | 核心 |
| 存储、索引与留存 | `traffic.go`（schema/`DeleteHost`/`DeleteOlderThan`/`DeleteAll`/`DeleteHostsExact`/`StageDeleteHostsExact`/`gcBlobs`/`reclaim`）、`blob.go`、`write_batch.go`、`write_lock.go`、`fts_queue.go`、`index_permissions_*.go`、`delete_recovery.go`、`real_dir.go` | SQLite 索引（`exchanges`/`exchange_bodies`/`blob_refs`/`stream_messages`/`exchange_rewrites`/`raw_tcp_streams`/`raw_udp` 等）+ FTS5 异步全文索引；内容寻址 blob（`_blobs/sha256`，大于内联阈值才落盘）；按 host/LIKE、时间、全部删除（可暂存回滚），删除后回收索引空间并 GC 无引用 blob | 存储/审计 | ~4k 行 | 核心（归档/undo 可精简） |
| 归档与互操作 | `archive.go`、`har.go`、`delete_recovery.go` | 任务归档导出/导入（`ExportHosts`/`ImportArchive`，与 `server/task_archives.go` 联动 `StageDeleteHostsExactForArchive`）；HAR 1.2 导入导出 | 用户态 IO | ~1.9k 行 | 附件（P4 明确保留，列为优化对象） |
| 回放与改写 | `replay.go`、`replay_captured.go`、`rewrite_flow.go`、`rewrite/`（`engine.go`/`rule.go`/`compile.go`/`trace.go`）、`rewrite_hooks.go`、`hookvm/`（`eval.go`/`stdlib.go`/`validate.go`） | 运营者 Replay 经录制代理发送（可绕过改写规则，nonce 一次性）；改写规则（method/url/header/body/status 的 set/replace/delete，明确 fail-open 且非安全控制）；受限 Go 解释器执行篡改 hook（`ARTEX_TAMPER_HOOKS_ENABLED` 默认关） | 用户态 IO / 流量变换 | ~4k 行 | Replay 核心；改写/hook 可选 |
| 协议扩展与入站口 | `stream.go`、`stream_evidence.go`、`stream_signals.go`、`wire.go`、`wire_hints.go`、`socks5.go`、`socks5_udp.go`、`raw_tcp.go`、`raw_udp.go`、`transparent*.go`、`browser_proxy.go`、`browser_routes.go`、`external.go` | WebSocket/SSE 消息录制、RawHTTP/RaceHTTP 原始交换录入（wire）、可选 SOCKS5(CONNECT+UDP) 与 Linux 透明 TCP 监听（默认经 `intercept.PinnedDialer`/`PinnedUDP4Resolver`）、浏览器任务级 loopback 代理与仅浏览器路由存储、外部交换录入 | 用户态 IO / 代理 | ~4.5k 行 | stream/wire/browser 核心；SOCKS5/透明 TCP 边缘 |
| 被动信号与分析（planner 喂料） | `signals.go`、`signal_rows.go`、`script_leads.go`、`surface.go`、`ai_surface.go`、`access_gaps.go`、`deception.go`、`decoy_evidence.go`、`decoy_guessed.go`、`llm_honeypot.go`、`observer.go`、`observer_state.go`、`lead_flow.go`、`causal.go`、`recon.go`、`oob.go` | 从已录制流量确定性抽取被动漏洞线索/攻击面/参数/AI 端点/路由来源/诱饵与蜜罐判定/因果拓扑/404 风暴/OOB 关联；零网络请求且不输出凭据原值 | 确定性分析/审计 | ~10k 行 | 核心（CTF 价值高） |
| 对比验证辅助（agent 工具） | `state_twin.go`、`access_replay.go`、`impact_facts.go`、`probe_compare.go`、`probe_contract.go`、`identity_diff.go`、`blind_diff.go`、`producer_consumer.go`、`repair_baseline.go`、`exchange_target.go` | 对已录制交换做对象流转/状态孪生/AuthMatrix 权限矩阵回放读取/盲注与时间对比/身份差异/JSON 契约探测/报告引证事实核对——只读分析，不发请求 | 确定性分析 | ~12k 行 | 核心（web 场景） |
| 噪声/防护/会话 | `pace.go`、`bash_preempt.go`、`stagnation.go`、`target_health.go`、`target_ban.go`、`login_guard.go`、`session_vault.go`、`request_guard.go`、`task_scope.go` | 请求节流、重复端点停滞告警与抢占 Bash、目标健康与 Retry-After 封禁退避、防账号锁定、RAM-only 浏览器会话库与凭据脱敏、工具读取的任务范围过滤 | 用户态保护 | ~4k 行 | 会话库/任务范围核心；节流/封禁属企业场景 |
| 凭据/证据读取接口 | `evidence.go`、`task_scope.go`、`exchange_target.go` | 供 `evidence/` 读取完整交换（头/体/blob）与存在性、归属校验（`ExchangeExistsForTask` 要求 `incomplete=0`） | 接口/审计 | 小 | 核心 |

## 3. 关键入口与核心类型

### 3.1 `intercept/`

- 规则引擎：`intercept/intercept.go:384` `Interceptor`（缓存编译规则、enabledTools、pending、reviewer/completer、targetStore/resolve、baseDigger）；`intercept/intercept.go:1558` `Match`（priority DESC 首条匹配；加载失败 fail-closed 返回 deny）；`intercept/intercept.go:1648` `MatchBuiltin`（仅 `[built-in]` deny 规则，会解包 `ExecuteExtraTool`）；`intercept/intercept.go:1841` `HandleAsk`（写 pending、阻塞等待/超时/turbo）；`intercept/intercept.go:1956` `Decide` / `:1993` `decide` / `:1978` `turboAccept`；`intercept/persistence.go:30` `MatchPersistence`（持久化工具绕过 allow 必须人工）。
- argv：`intercept/argv.go:78` `ParseSimpleCommand`（只接受单一 simple command；pipeline/重定向/赋值/子shell/后台/wrapper `command builtin env exec eval`/任何展开一律拒绝）；`intercept/argv.go:174` `ArgvPrefix`（按 arity 表取 program+subcommand 前缀，前缀 token 必须 literal 且非 flag）；`intercept/argv.go:218` `ParseArgvPattern`（JSON 数组 1–8 token）；`intercept/argv_compound.go:2389` `wrapperSpecs` 与 `:2830` `stripOneWrapperCandidates`（deny/ask 规则剥离 wrapper）；`intercept/argv_compound.go:2751` `gosu`、`:2756` `su-exec`、`:2769–2794` daemontools 链（`setuidgid/envuidgid/envdir/softlimit/setlock/pgrphack`）；`intercept/alwaysallow_denylist.go:16` `alwaysAllowDenylist`、`:103` `CheckArgvAllow`、`:113` `AlwaysAllowPrefix`。
- target gate：`intercept/target_gate.go:231` `CheckTargets`、`:272` `CheckPinnedURL`、`:424` `run`（判定主流程）、`:746` `scopeGrantCover`；`intercept/target.go:46` `NormalizeTarget`、`:148` `normalizeHost`；`intercept/target_extract.go:113` `extractDeclared`（+`:322` `scanWithDepth`）、`:86` `ExtractTargets`、`:22` `noTargetTools`；`intercept/target_command.go:108` `scanCurlOrWget`、`:234` `producerBudget`；`intercept/target_request.go:135` `RequestTargets`；`intercept/target_rendered.go:36` `GateRenderedURL`、`:58` `GateRenderedCommand`；`intercept/target_lookup.go:30` `LookupAllowed`；`intercept/target_exempt.go:38` `ValidateExemptionHost`、`:229` `IsNonPublicAddr`；`intercept/target_dial.go:46` `PinnedDialer`、`:100` `PinnedDialerDirect`、`:117` `PinnedDialerDirectAt`、`:158` `dialTargetVia`、`:383` `DialSOCKS5`、`:433` `PinnedUDP4Resolver`、`:478` `resolveTargetUDP4`；`intercept/target_redirect.go:39` `RedirectCheck`、`:55` `checkRedirectHop`。
- LLM 裁判：`intercept/intercept.go:794` `Judge`、`:743` `GetJudgeConfig`；`intercept/prompt.go:50` `DefaultJudgePrompt`、`:20` `EffectiveJudgePrompt`、`:162` `ParseVerdict`；`intercept/closed_judge.go:33` `closedQuestions`、`:47` `destructiveQuestions`、`:52` `JudgeArgumentCap`；`intercept/review_context.go:57` `BuildReviewInput`。
- stateful guard：`intercept/stateful_guard.go:47` `StatefulGuardEnabled`、`:5185` `ClassifyHTTPAction`、`:5325` `CheckStatefulTool`、`:5356` `CheckStatefulBaseline`、`:5383` `RecordStatefulReadOnly`；mutating 分类主体 `:1456` `commandMatchesMutatingHTTP`、`:863` `httpieArgsMutating`、`:1546` `mutatingThroughExecWrapper`、`:692–743` mutating 正则；`intercept/stateful_guard_launcher.go:29` `launcherCommandReadings`（tmux/bwrap 拆命令）。
- 风险评分：`intercept/risk.go:212` `ScoreRisk`、`:185` `EffectiveCommand`、`:54` `shellSignals`。
- egress 协同：`intercept/runtime_egress.go:126` `runtimeEgressOwnsCall`、`:138` `runtimeEgressMayOwnCall`、`:208` `workerCommandExemptions`。

### 3.2 `traffic/`

- 录制主体：`traffic/traffic.go:253` `Traffic`、`:489` `Open`（CA 树校验、索引/STAGING 初始化、go-mitmproxy 装配 `:605-637`）、`:1042` `sink`、`:1245` `record`、`:1310` `recordViewsWithPolicy`、`:1336` `writeViews`、`:3498` `ScopedTools`、`:3500` `tools`（`traffic_search/get/blob/messages` + identity_diff/surface/object_flow/blind_diff/ai_surface/signals/state_twin）；`traffic/capture.go:52` `CaptureMarkerUser`、`:268` `CaptureToken`、`:492` `TaskProxyURL`、`:1025` `PinUpstream`；`traffic/cakey_unix.go:17` `restrictCAKey`；`traffic/request_guard.go:25` `Requestheaders`；`traffic/pace.go:30` `sink.Requestheaders`。
- 存储/留存：`traffic/traffic.go:2409` `DeleteHost`、`:2456` `DeleteOlderThan`、`:2512` `DeleteAll`、`:2841` `DeleteHostsExact`、`:2878` `StageDeleteHostsExact`、`:2885` `StageDeleteHostsExactForArchive`、`:2950` `RecoverHostDeleteStages`、`:3260` `gcBlobs`、`:3161` `reclaim`、`:1841` `Blob`、`:1861` `BlobRange`；`traffic/blob.go:31` `stageBlob`；调用方 `server/traffic_retention.go:58,106`（留存清扫）、`server/task_archives.go:228,271,411`（归档导出/暂存删除/导入）。
- 证据接口：`traffic/evidence.go:36` `ExchangeExists`、`:55` `ExchangeExistsForTask`、`:73` `ReadEvidence`、`:174` `LatestProbeResponse`；`traffic/task_scope.go:46` `scopeTaskIDs`、`:57` `checkExchangeTask`。
- 写入其他来源：`traffic/stream.go:761` `StreamMessages`、`traffic/stream_evidence.go:31` `StreamTranscript`、`traffic/wire.go:50` `RecordWireExchange`、`traffic/raw_tcp.go:131`、`traffic/raw_udp.go:44`、`traffic/external.go:34` `RecordExternal`、`traffic/browser_routes.go:97` `RecordBrowserRequest`。
- 回放/改写：`traffic/replay.go:164` `Replay`、`traffic/replay_captured.go:19` `ReplayCaptured`、`traffic/rewrite_flow.go:1072` `RewriteInfo`、`traffic/rewrite/rule.go:45-55` action 常量、`traffic/rewrite/engine.go:1` 包注释（规则非安全控制）、`traffic/rewrite_hooks.go:44` `HookDef`、`traffic/hookvm/eval.go:1` 受限 Go 解释器。
- 归档/HAR：`traffic/archive.go:87` `ExportHosts`、`:319` `ImportArchive`；`traffic/har.go:205` `ImportHAR`、`:746` `ExportHAR`。
- 入站扩展：`traffic/socks5.go:248` `StartSOCKS5`（`:213,:228` 默认挂 `intercept.PinnedDialer("socks5", false)` / `PinnedUDP4Resolver`）、`traffic/transparent.go:203` `StartTransparentTCP`、`traffic/browser_proxy.go` `BrowserProxyConfig`、`traffic/raw_tcp.go:131`。
- 被动分析：`traffic/signals.go:114` `Signals`、`:124` `SignalsWithOptions`、`traffic/surface.go:77` `Surface`、`traffic/ai_surface.go:90` `AISurface`、`traffic/state_twin.go:1324` `StateTwin`、`traffic/access_replay.go:94` `AccessExchange`、`traffic/identity_diff.go:55` `DiffIdentity`、`traffic/blind_diff.go:116` `DiffBlind`、`traffic/causal.go:141` `CausalAnalyzer`、`traffic/observer_state.go:205` `TaskLeads`、`traffic/recon.go:406` `ReconCoverage`、`traffic/observer.go:55` `SetObserver`。
- 保护/会话：`traffic/login_guard.go:683` `AdmitWireLogin`、`traffic/session_vault.go:2639` `ResolveSessionCredentials`、`traffic/pace.go:30`、`traffic/bash_preempt.go:206` `BashLoopGuard`、`traffic/stagnation.go`、`traffic/target_health.go`、`traffic/target_ban.go`、`traffic/oob.go:14` `SetOOBStore`。
- 与 evidence/finding 的联动（externally）：`evidence/store.go:146` `prepare`（`:170` 归属校验、`:191` `ReadEvidence` 复制快照、`:228` `RewriteInfo` 标注改写）、`:282` `Record`、`:297` `Bind`、`:379` `bindTx`；API 层 `server/finding_traffic.go:138` 种工具、`:191` 注册路由；agent 绑定工具参数在 `server/orchestration.go:1096`。

## 4. 数据流

### 4.1 命令审批流（intercept）

1. 工具调用进入 PreToolUse hook（服务层 `guard`/`server` 调 `Match` / `MatchBuiltin` / `MatchPersistence` / `Judge`，见下文"调用点"）。
2. `Match`（`intercept/intercept.go:1558`）按 priority 从高到低遍历缓存规则：
   - `regex`：正则匹配 `tool_name`/`tool_input`（有 ASCII needle 预过滤）；`bad` 规则（模式编译失败）匹配一切并按 deny 失败关闭。
   - `argv` 规则仅对 `Bash` 生效：**allow** 走 `ParseSimpleCommand`+`ArgvPrefix` 严格要求整条命令是单一简单命令且前缀精确相等（带 pipeline/重定向/`sh -c`/wrapper/展开 ⇒ 无法派生前缀 ⇒ allow 不生效）；**deny/ask** 走 `matchShellArgv`（`argv_compound.go`）会遍历复合命令中每条简单命令、剥离已知 wrapper（sudo/env/xargs/tmux/bwrap/gosu/su-exec/chpst/daemontools 链等）、递归进入 `eval`/`sh -c`/解释器 payload；命令中某部分“可能匹配”（变量、动态构造）时返回 `argvPossible`，deny 规则降级为 ask（超时 deny），ask 规则照常 ask。
3. 无规则命中时走 LLM 兜底裁判（closed-question 模式默认）；解析失败/调用失败默认 ask（人工）。
4. `allow` 直接放行（记录 decided）；`deny` 阻断；`ask` 进 `HandleAsk`：写 pending → 等用户 `Decide`（或规则超时：超时动作可 allow/deny；`HumanOnly` 的 ask 即便 Turbo 也须人工）→ 落库审计（`Log`/`CreateDecidedIntercept`、`auditFor`）。
5. 放行前还有 target gate（见 4.2）：`CheckTargets` 抽取调用声明的目标→block rules（先于解析，URL 规则按原文匹配，有已记录局限）→ 豁免（derived/stored）→ 仅对“已被 pin/豁免/grant 批准的名字”做 DNS 解析（未批准的名字不解析、按名字请求）→ IP/CIDR 规则二次匹配 → egress grant / pin（`coveringPin`，代理链路上 pin 为 name-only）→ 未覆盖目标进 `RequestTargets`（每 (scope,host,port) 一条持久请求行，等待或返回 `TARGET_APPROVAL_PENDING`）。
6. 用户点击（`Decide`）：target 请求在审批时解析名字（若按名字请求），重查 block rules，然后 pin 住“展示的/解析出的地址”；超时永不 pin。审批审计落库 `intercept_pending`/target decision 行 + `Audit`（含 `Targets`、解析器、pin version、`NameOnlyEffective`、`ExemptVoid` 等）。
7. 真正建连时再复核：`PinnedDialer`（`target_dial.go:46`）从 ctx 取 `TargetScope`（丢失即 `TARGET_GATE_UNAVAILABLE` 失败关闭），`dialTargetVia` 对实际拨号地址做 `fresh` 解析、规则/豁免/grant/pin 判定，非 derived 覆盖时 **只拨比对过的 IP 列表**（`dialAddrs`），不重新按名字拨；无覆盖则创建/查找请求并立刻失败（不等待）。`RedirectCheck` 对每个 redirect hop 用同一 `targetCheck.run`，未覆盖即失败并留请求行；`DialSOCKS5`/`PinnedUDP4Resolver` 对 SOCKS5 CONNECT/UDP 同样复核。
8. 沙箱强制模式下 `CheckTargets` 可被 `runtimeEgressOwnsCall` 短路（Bash/py_exec 由沙箱 egress 代理自身强制），但仅当该 task 无启用 block/allow 规则；否则仍走经典扫描。

### 4.2 流量录制流（traffic）

1. 客户端接入：沙箱 egress 代理以 `Proxy-Authorization: artex-capture` + token（+ task id/call token）把请求链到录制代理（`traffic/capture.go:33-52`）；本地 Bash 用 `egress.PaceUser` 标记；面板 HTTP 客户端用 `artex-task`/`artex-panel`；`admit`（`p.SetAuthProxy(t.admit)`，`traffic.go:605`）只在连接的首个请求读取并校验 marker，未知/伪造凭证拒绝，之后连接路由固定。`SetUpstreamProxy` 决定出站（直连默认、全局 egress 代理、pin 腿、sandbox direct leg）。
2. 流经 go-mitmproxy：`sink.Requestheaders`（`traffic/pace.go:30`）剥离 Proxy-Authorization，按噪声配置节流，异 host 请求另开上游连接；`request_guard.go:25` 拒绝 TRACE/TRACK 与一个请求两个 host。请求/响应 hook 应用快照化的 rewrite 规则（请求快照保存在 `rewrite_flow.go`，失败回滚，保证记录的仍是客户端原始请求与目标原始响应，trace 单独落 `exchange_rewrites`）。
3. 落库 `record()`（`traffic/traffic.go:1245`）→ `writeViews`（`:1336`）：计算 host / `url_template`（参数化路径）/ path / url；索引前解码压缩 body；大于内联阈值的 body 先写 `_blobs/.staging` 再在写锁下 rename 为内容寻址 blob；在 `wmu` 锁内一次事务写 `exchanges` + `exchange_bodies` + `blob_refs` + 改写 trace + `ex_fts_pending`（FTS 由 `fts_queue.go` 后台建索引），随后触发 observers（recon / wire_hints / bashLoop / stagnation / passive signals / causal / planner leads）。
4. 流式与其它入口：WS/SSE 在 `stream.go` 以 `stream_messages` 记录（一条 exchange + 有序消息，超限写 meta 行）；RawHTTP/RaceHTTP 用 `wire.go:50` 记原始 wire 字节（`incomplete` 标志不满足覆盖证明）；可选 SOCKS5/透明 TCP 监听把连接经 `intercept.PinnedDialer` 复核后再转发并分别记 `raw_tcp_streams`/`raw_udp_datagrams`。
5. 读取：agent 工具（`ScopedTools`）按 `task_id` 过滤（无 task 上下文即拒绝，`task_scope.go:46`），`traffic_search` 只回轻量索引，`traffic_get` 取头+截断正文+blob 指针，`traffic_blob` 分段读，`traffic_messages` 读流；分析工具（signals/surface/state_twin/...）只读 SQLite/blob，不发网络请求。
6. 绑定为 finding 证据：`evidence.Store.prepare`（`evidence/store.go:146`）先校验 exchange 归属本 task 且 `incomplete=0`（`:170`），再 `ReadEvidence` 把头/体（流则用 `StreamTranscript` 展开）复制到 evidence store 的内容寻址 body 文件，规范化并生成快照 ID（`:191-220`），再查 `RewriteInfo` 标注是否被改写（`:228-239`），由 `AddFindingTrafficTx` 写入 finding 绑定。之后 traffic 的删除/留存**不影响**已绑定证据（body 是拷贝）；`SourceTrafficID` 用于回查原交换是否存在。
7. 留存/删除：`DeleteOlderThan`（`traffic.go:2456`，由 `server/traffic_retention.go:58,106` 触发）与 `DeleteHost`/`DeleteHostsExact`/`DeleteAll` 在一个同步事务里删 exchanges、bodies、FTS、stream_messages、blob_refs（legacy 目录树先 stage 再在 commit 后 reap，失败可回滚），清空 signal cache、失效 causal 状态，再 `reclaim()` 做增量 vacuum + FTS merge，`gcBlobs()` 删掉 `blob_refs`（及 legacy `@blob` 指针）不再引用的 blob。任务归档走 `ExportHosts` 导出（带快照）→ `StageDeleteHostsExactForArchive` 暂存删除 → 归档提交后由 `RecoverHostDeleteStages` 清理。

## 5. 安全边界现状清单

> 以下均为现状描述，不提议放宽；逐条给出强制点位置与已知可绕过/依赖点。

### 5.1 target gate（intercept）

1. **调用顺序与失败关闭**（`guard/guard.go:300-403`）：内置 deny 先判（`MatchBuiltinCall`）→ 持久化/发现状态工具走人工审批（`MatchPersistence`/`MatchFindingStatusApproval`，用户 allow 规则不能跳过）→ 规则 `Match` → 未命中时 LLM 裁判 `Judge` → 胜出决策取最严（deny>ask>allow，`guard/guard.go:421-457`）→ `CheckTargets` → `RequestTargets`（合并 ask）→ `HandleAsk` → 再次 `CheckTargets`。`CheckTargets` 返回任何 `Code` 即阻断。
2. **规则库不可读/坏规则 fail-closed**：`loadLocked`（`intercept/intercept.go:523`）读取失败则每次调用 `Match` 返回 deny（`:564`）；编译失败的 deny/ask 规则变为无条件 deny（`:543-552`）；编译失败的 allow 规则直接忽略（不放行）；`enabledTools` 设置格式错误回退默认工具集（`:571-589`）；保存的列表含 Bash 时自动补 `py_exec`（`:593`）；`IsToolEnabled` 在缓存为空/加载失败时按 true 处理（注释 `:520-522`）。
3. **gate 开关与作用域**：`TargetScope.Enabled()` 为 nil/false 时 `CheckTargets` 立即返回（`intercept/target_gate.go:232`）；作用域必须是 task 或 conversation 之一（`scope.ref()` 校验）；`PinnedDialer` 对 `scoped=true` 的客户端在 ctx 丢失 scope 时返回 `TARGET_GATE_UNAVAILABLE`（`intercept/target_dial.go:70-89`）；`scope.Interceptor==nil` 同样失败关闭（`:87-88`）。
4. **目标抽取失败关闭**：`extractDeclared` 标记 `incompleteReason` 时，若已有声明目标则先跑规则，最终一律阻断 `TARGET_GATE_UNAVAILABLE`（`intercept/target_gate.go:246-265`）；目标扫描有 `producerBudget` 步数/字节预算，耗尽同样按 incomplete 处理（`target_command.go:234`）；URL/命令无法解析时 `undeterminedTarget` 阻断并记 decided 行（`target_rendered.go:123`、`target_dial.go:169`）。
5. **阻断规则先于解析**：URL 类规则（exact_url/fuzzy_url）按调用原文匹配，仅一次（`target_gate.go:454-466`，注释已承认大小写/编码/尾斜杠/运行时构造可规避）；domain/IP/CIDR 规则在解析前匹配声明形式，解析后再对 IP 匹配（`:471-480,:625-631`）。被 block 的 host 即使有豁免或 pin 也被阻断（`:450`）。
6. **只解析已批准的名字**：未被 pin/存储豁免/egress grant 命名的域名不查询 DNS，按名字请求审批（`:595-617`，防 DNS 外带）；解析失败先于 grant 判定并失败关闭（`:524-531`）；审批时才解析，解析到被 block 的地址则拒绝且不 pin（`intercept/intercept.go:2007-2017`）。
7. **pin 覆盖与地址绑定**：pin 必须覆盖本次解析的全部地址（`coveringPin`，`nameOnly` 时只按名字，用于代理由上游选地址的路径，`:496,:552`）；`dialTargetVia` 用 `fresh` 重新解析比较（`target_dial.go:158-256`），非 derived 覆盖时**只连接已比对 IP**（`dialAddrs`，`:319`）；`PinnedDialerDirectAt` 的 `at` 不在比对集合内即失败（`:249-255`）；**derived 豁免是唯一不比较的分支**（`:239-241`，直接按收到的地址/ `at` 拨号）。
8. **redirect / SOCKS5 / UDP 同规**：`RedirectCheck` 对每个 hop 跑同一 `targetCheck.run`（`target_redirect.go:39-87`），不等待审批（`WaitBound=0`），只创建请求行；`DialSOCKS5`/`PinnedUDP4Resolver`（`target_dial.go:383-521`）在无 enabled scope 时仍强制全局 block 规则并对解析后地址再匹配；SOCKS5/透明 TCP 默认挂这两个 dialer（`traffic/socks5.go:213,228`）。
9. **豁免边界**：存储豁免仅限精确 host:port，且 `ValidateExemptionHost`/`IsNonPublicAddr` 拒绝 metadata/link-local/未指定/组播等（`intercept/target_exempt.go:38,229`）；`derived` 豁免来自配置/平台自身服务；worker 专属豁免（沙箱自有代理端口、`ARTEX_ADB_ENDPOINTS`）仅对 worker 命令生效且不覆盖 block 规则（`intercept/runtime_egress.go:204-238`）；单次调用最多请求 5 个未 pin 目标（`target_gate.go:32`）。
10. **审批与审计**：`RequestTargets`（`intercept/target_request.go:135`）每 (scope,host,port) 一条持久行，可合并规则 ask；`Decide` 是唯一创建 pin 的路径（人工点击或 Turbo 自动点击，`intercept/intercept.go:1956-2048`）；超时永不放行 pin（`target_request.go:296-300`）；Turbo 只自动 allow、绝不 deny、不越过 `HumanOnly`（规则 deny 存在时 ask 标 HumanOnly，`intercept.go:1579-1590`）；每次 block/use 都尽力写 `target_decisions`/intercept 审计行（`target_gate.go:690-737`，允许用途按进程去重记录）；`TaskActivityEmitter` 要求 task 上下文与 scope 一致且非会话（`intercept.go:76-85`）。
11. **已知非绝对严格的点（代码自述/可绕过面）**：URL 规则按原文匹配（编码/大小写/动态构造）；allow 规则 prefix 后 flags 不受约束（由 denylist 兜底）；derived 豁免不比较地址；name-only pin 依赖上游代理自身的 allowlist；gate 依赖调用方正确在 ctx 上传 `TargetScope`（转发的 HTTP 客户端必须带 scope）；dial 时未覆盖目标只创建请求并立即失败（不等待）。

### 5.2 intercept 强规则与 argv 门控

1. **allow 规则严格单命令**：`ParseSimpleCommand`（`intercept/argv.go:78`）拒绝 pipeline/list/子壳/重定向/赋值/后台/wrapper（`command builtin env exec eval`）/任意展开；`ArgvPrefix`（`:174`）前缀 token 必须字面量且非 flag；`Match` 的 allow 分支只在 `prefixOK` 且前缀按长度精确相等时命中（`intercept.go:1534-1548,1741-1747`）。⇒ `sh -c`、管道、重定向、变量拼接的命令**不会继承 allow**。
2. **allow 程序黑名单**：`alwaysAllowDenylist`（`intercept/alwaysallow_denylist.go:16-53`）代码内写死、无配置/环境变量，含解释器与 shell、各类 launcher（env/sudo/xargs/tmux/bwrap/`gosu`/`su-exec`/`setuidgid`/`softlimit`/`chpst` 等）、包管理器、git/cmake、带执行 flag 的工具（sqlmap/nmap/ffuf/wget/sort/...）、编排与破坏性命令；`argvProgramName`（`:59`）做 basename/小写/去版本后缀/`.py/.sh` 等归一；`CheckArgvAllow`（`:103`）在规则编译（`compileRule` `intercept.go:318`）和 `AlwaysAllowPrefix`（`:113`）两处强制。
3. **deny/ask argv 规则遍历复合命令并剥离 wrapper**：`matchShellArgv`（`argv_compound.go`）+ `wrapperSpecs`（`:2389`）+ `stripOneWrapperCandidates`（`:2830`），递归进入 `eval`/shell `-c`/解释器 payload，未知选项超近似（尝试 0/1 参两种读法，上限 `argvMaxWrapperCandidates`）而不是判定不匹配；命令中无法静态确定的部分返回 `argvPossible`，deny 规则**降级为 ask（超时 deny）**、ask 规则保持 ask（`intercept.go:1555-1623`）。
4. **commit `d49aed2f`（gosu/su-exec/daemontools）实际逻辑**：在 `wrapperSpecs` 新增 `gosu`（`noOptions:true`、`stopExact: -h/-?/--help/-v/--version`、`posBeforeCmd:1`）、`su-exec`（`noOptions:true`、`posBeforeCmd:1`）、`setuidgid`/`envuidgid`/`envdir`（`noOptions:true`、`posBeforeCmd:1`）、`softlimit`（短选项带值 `acdflmoprst`）、`setlock`（`posBeforeCmd:1`）、`pgrphack`（`noOptions:true`），并同步把 `gosu su-exec setuidgid envuidgid envdir softlimit setlock pgrphack` 加入 allow 黑名单（`alwaysallow_denylist.go:29-30`）。`noOptions` 分支（`argv_compound.go:2835-2850`）把第一个参数无条件当位置参数（因此 `-0` 是 uid 0 而非选项），仅精确 `stopExact` 视为不执行命令；`len(args)<=posBeforeCmd` 视为不运行命令（fail-safe 跳过剥离）。效果：`gosu www-data curl -X POST ...` 这类命令在 mutating 分类与 argv deny/ask 规则里都会被剥到 `curl ...` 正确识别；`gosu www-data echo curl -X POST ...` 只剥到 `echo`，不误判；`gosu -v ...`/`--help` 不剥，不会误解。
5. **regex 规则**：对 `tool_name`/`tool_input` 匹配（`intercept.go:1756-1783`）；对 deny/ask 还会匹配 shell 解码后的视图（去引号/反斜杠、`$'...'`、py_exec code），allow 只匹配原文，不会因解码扩大允许范围。
6. **stateful guard**：`StatefulGuardEnabled` 默认开（`intercept/stateful_guard.go:47`）；`ClassifyHTTPAction`（`:5185`）判定 mutating（method override、原始请求行、body flag、httpie、curl/wget 配置与缩写选项、脚本 one-liner、exec wrapper、adb shell、tmux/bwrap/gosu 等 launcher）；变更请求前要求只读基线（`:5356`），每 (task,host) 同时一个 intent 持租约（`:5325`，TTL 默认 900s）。

### 5.3 egress 与 sandbox 关系（intercept ↔ traffic ↔ sandbox）

- 记录代理本身**没有目标校验**（`traffic/capture.go:40-45` 明说），其安全依赖调用方：沙箱强制模式下由 task egress 代理的策略/allowlist 把关，再链到录制代理；面板侧 HTTP 客户端（WebFetch、custom http、enrich、target_fingerprint 等）用 `intercept.PinnedDialer`；SOCKS5/透明 TCP 默认挂 `intercept.PinnedDialer`/`PinnedUDP4Resolver`。
- 沙箱强制模式下 `CheckTargets` 可被 `runtimeEgressOwnsCall` 短路（仅 Bash/py_exec 且 ctx 带 `WithRuntimeEgress`，`intercept/runtime_egress.go:126`），并且只有在该 scope 为 task 且**没有任何启用 block/allow 规则**时才跳过经典扫描（`:138-171`）；会话 scope、有规则、自定义工具通用 preflight 仍走 target gate（注释 `:27-34`）。
- 任务自有 egress 代理名/上报地址只对 worker 命令派生豁免（`runtime_egress.go:188-202`），且 block 规则优先；ADB 端点豁免拒绝 metadata/link-local/0.0.0.0/8/组播，仅精确 host:port（`:252-302`）。
- traffic 的 `browser_proxy.go` 把浏览器连接固定到 Traffic 的 task 归属与策略 dial；`browser_routes.go` 记录仅浏览器可见的请求，供 surface/signals 提示覆盖缺口。

### 5.4 traffic 侧边界

- **CA 私钥**：`Open` 先 `checkCATree` 拒绝 symlink/硬链接，`restrictCAKey`（`traffic/cakey_unix.go:17`）通过目录内文件描述符把 `mitmproxy-ca.pem` 设为 0600、不按路径 chmod；证书文件可读供工具信任。
- **身份与归属**：`captureToken` 认证沙箱代理 marker；`taskAuthKey` 另签每任务本地归属凭证，防止本地 Bash 伪造 capture marker 或别人的 task_id（`traffic.go:329-342`）；`requireAuth` 可要求 loopback 也认证；未知/伪造凭证与非 loopback 一律拒绝（`capture.go` 注释）。
- **请求卫生**：Proxy-Authorization 在转发/记录前剥离（`pace.go:19-30`）；`request_guard.go` 拒绝 TRACE/TRACK（要求走 RawHTTP）与名字两个 host 的请求。
- **改写与 hook 非安全控制**：`traffic/rewrite/rule.go:6-7` 明确规则 fail-open；`rewrite_hooks.go:24-41` 的 Go hook 默认关闭（opt-in），在受限解释器内带超时/内存预算。
- **读取范围与脱敏**：`ScopedTools`/`Tools` 的工具按 `task_id` 过滤，无 task 上下文 fail-closed（`task_scope.go:46-55`）；custom tool 秘密头/body/URL userinfo 在持久化与 FTS 前替换为 `[REDACTED:custom-tool-secret]`（`traffic.go:1186-1215`）；`session_vault.go` 仅在 RAM 保存会话 cookie/token 并做脱敏，注释明确不入 SQLite/pg/归档/HAR。
- **证据不可被留存删除**：已绑定 finding 的 body 由 `evidence` 复制；`DeleteOlderThan`/`DeleteAll` 注释与实现均只删 traffic 自身数据（`traffic.go:2453-2455,2506-2508`）。
- **删除语义注意点**：`DeleteHost` 是 host 子串 `LIKE` 匹配（镜像 UI 过滤），`DeleteHostsExact` 才是精确匹配（`traffic.go:2403,2836`）；精确删除可 `StageDeleteHostsExact` 并可回滚；归档删除有 `delete_recovery.go` 恢复流程。

## 6. CTF 视角

### 6.1 与 `docs/PLAN-ctf-focus.md` 的关系

- P1–P4 均未把 `traffic/`、`intercept/` 列为移出/删除对象；两者是平台核心资产。
- 红线（PLAN §红线 + AGENTS.md）：不得为 CTF 便利放宽 scope/target gate、egress、sandbox、intercept 强规则、认证/密钥掩码；本笔记描述的 gate/审批语义属于**不可放宽**项。
- P4 保留的 `archivestore/` 是 S3 客户端；`traffic/archive.go` 是本地任务归档的导出/导入实现，两者不同层。P3 的目录归置不涉及这两个目录。

### 6.2 录制层必须保留

- go-mitmproxy 录制主链路（认证路由、sink 记录、SQLite 索引 + blob + FTS、WS/SSE、wire、浏览器代理）与 `traffic_search/get/blob/messages` 工具。
- evidence 绑定链路：归属校验（`ExchangeExistsForTask` 要求 `incomplete=0`）、`ReadEvidence` 复制快照、`RewriteInfo` 标注、绑定 API 与 `get_finding_traffic`。
- 任务范围过滤、CA 私钥锁定、capture token/任务归属凭证、Proxy-Authorization 剥离、custom tool 脱敏、session vault 的 RAM-only 与脱敏。
- 留存与删除三件套（`DeleteOlderThan`、`DeleteHost(s)Exact`、`DeleteAll`）及其与证据隔离的设计。
- 被动信号/攻击面（`signals`/`surface`/`ai_surface`/`script_leads`/`decoy_*`/`causal`/`recon`）与对比工具（`state_twin`/`identity_diff`/`blind_diff`/`access_replay`/`probe_compare`）——CTF web/pwn 场景直接给 agent 供料，建议保留。
- 改写规则与 Replay 对 CTF 绕过滤/竞态很有用，建议保留；tamper hooks 默认关，可留给 CTF 需要时开启。

### 6.3 企业场景、可评估精简/降优先级的点（均需所有者批准，仅"建议评估"）

- **stateful guard**（约 10k 行）：面向"多 intent 并发协作 + 长任务"的基线/租约协议，且默认开启；单 agent CTF 场景收益有限但会拦住首发的变更请求（要求先 GET 基线）。可评估 CTF 下是否按任务默认关闭或保持现状（涉及边界语义，需提议）。
- **噪声/速率层**：`stagnation.go`、`target_health.go`、`target_ban.go`、`bash_preempt.go`、`pace.go`（约 2.5k 行）面向真实黑盒目标限流/封禁；CTF 靶场一般无速率限制，可按场景调参或降优先级，不建议直接删（回环判停对长扫描仍有价值）。
- **SOCKS5(UDP ADB)/透明 TCP 监听**：opt-in 且依赖额外网络能力（firewall/nft），CTF Docker-only 场景大多不用，可维持 opt-in 不动。
- **HAR 导入导出、归档 undo/recovery**：运行期价值低于核心录制，但 P4 已定"归档保留、列为优化第一步"。
- **LLM 裁判**（closed-question + freeform）：对 CTF 的攻防动作分类可用，可保留默认；如果 CTF 只关心规则门控可评估是否降低调用频率（失败默认 ask，属保守方向）。

### 6.4 CTF 视角下的注意点

- 目标 gate 的"每 host 首次需要人工审批并 pin"是 CTF 体验的关键交互点：靶场 IP/域名需要事先 pin 或豁免，否则每个新 host 都要点审批（这属于授权模型，不能擅自放宽）。
- `alwaysAllowDenylist` 拒绝给 `nmap/ffuf/sqlmap/wget` 等建 allow 规则，即使它们在 CTF 中很常用——属于有意保守设计，调整需所有者批准。
- `PinnedDialer` 只连比对过的地址、`RedirectCheck` 逐跳复核，会让 DNS rebinding 类 CTF 题被直接拒绝；这是安全边界预期行为。

## 7. 疑问与值得深入的点

1. **gate/intercept 的调用点不在本次两个目录内**：实际 PreToolUse 编排在 `guard/guard.go:300-403`（以及 `server/customtool.go:388-404`、`agent/webfetch.go:36-38`、`agent/wiretools.go:374,523`、`enrich/enrich.go:301,339`、`server/target_fingerprint.go`）。这些调用点是否完整覆盖所有网络工具（特别是自定义工具/脚本渲染路径）值得后续跨目录核对。
2. **stateful guard 的定位与 CTF 适配**：`StatefulGuardEnabled` 默认 on、基线+租约位于 intercept 但语义更像"协作质量"而非授权边界；是否应在 CTF 模式下调整默认值需要所有者定夺（PLAN 红线是否覆盖它需澄清）。
3. **URL 规则的已知局限**（`target_gate.go:456-459` 自述：编码/大小写/尾斜杠/运行时构造可绕过）：CTF 题目里 URL 经常被 agent 编码构造，是否存在"看起来被 block 实际没拦"的体验/安全问题？文档与提示词是否需要提醒优先用 domain/IP/CIDR 规则？
4. **`DeleteHost` 子串 LIKE 删除**：`traffic.go:2403` 注释说镜像 UI 过滤，但主机名互为子串（如 `a.example.com` 与 `example.com`）可能误删；是否需要给 panel 删除加精确匹配预览/二次确认（不影响已绑定证据）。
5. **`traffic/archive.go` 与 `archivestore/`、`server/task_archives.go` 的职责切分**：P4 待审时需确认任务归档的 local 路径与 S3 路径各自范围、`StageDeleteHostsExactForArchive` 的恢复流程是否只在本地归档使用。
6. **`docs/traffic-rewrite-rules.md` 与代码一致性**：本次按代码确认了 rewrite 规则模型（`rewrite/rule.go:45-75` 的 9 个 action、request/response phase、fail-open、`Sensitive` 值不落 trace）；文档是否已同步未逐条核对，值得后续 diff。
7. **`traffic/socks5.go` 等入口未逐一读全**：SOCKS5 认证（`socks5_auth` 测试存在）、透明 TCP 的 Linux 实现细节超过本次范围；若 P3 要动 `cmd/artex-android-surface` 或网络能力，需要复查这两处。
8. **`DerivedExemptions` 的语义边界**：`derived` 豁免在 dial 时不重解析、不比较地址（`target_dial.go:239-241`），其安全性完全依赖 `derivedExempt` 注入方（平台自身端点/沙箱自有代理）的配置；是否所有注入点都在 server 层且不可被工具参数影响，值得跨 `server/` 复核。

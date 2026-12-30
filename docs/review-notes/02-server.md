# server/ 审阅笔记（面板 HTTP 服务层）

审阅对象：`/data/ARTEX-CTF/server/`（只读，2026-12-30）。
实测规模：600 个 `.go` 文件 / 178,480 行；其中 422 个 `*_test.go`（106,613 行），非测试文件 177 个（71,840 行）。
唯二子目录：`perm/`（1 个文件，权限枚举）与 `webui/`（**仓库内不存在**，`webui/dist` 由 `Dockerfile:37` 从 `web/out` 拷入，供 `-tags embedui` 嵌入）。

---

## 1. 一句话总述

`server/` 是 ARTEX 唯一的进程入口层：把 PostgreSQL（`db/`）、MITM 录制代理（`traffic/`）、审批门（`intercept/`）、LLM 角色（`agent/`）、沙箱 runner（`sandbox/`）装配成一个单二进制，对外只暴露一个 JSON HTTP + SSE API（345 条路由）与内嵌的静态控制台。

---

## 2. 功能簇 / 文件组 → 作用

按"一行一簇"归类（行数为非测试文件的主要成员）：

| 功能簇 | 大致作用 | 代表性文件 | CTF 核心？ |
|---|---|---|---|
| 装配与生命周期 | 构造 Server/Manager/Engine，开库、开代理、开监听、接线 agent | `assembly.go`(663) `server.go`(6480) `manager.go`(3272) `engine.go`(3048) | 是 |
| 路由与权限 | 每条路由必须登记权限，缺失即 403；两级权限模型 | `routes.go` `perm/perm.go` | 是 |
| 认证与会话 | HS256 JWT + `user_sessions` 行 + password_version 撤销代 | `auth.go`(1385) `principal.go` `login_limit.go`(598) `login_guard.go` `env_scrub.go` `envseal.go` | 是 |
| 任务生命周期 | 创建/删除/暂停/恢复/超时/重定目标/批量控制/准入排队 | `task_control.go`(565) `goals.go`(960) `task_list.go` `task_metadata.go` `retarget.go` `task_outcome.go` `engine_timeout.go`(660) | 是 |
| 人在环审批 | 工具/目标级 pending 决策、ask_operator、Turbo 自动放行、豁免表 | `intercept.go`(1017) `ask_operator.go`(373) `intercept_pending_summary.go` `target_gate_posture.go` | 是（CTF 也要，但需可关） |
| Scope / target gate / egress | operator 输入 → task_scope / path_scope(Landlock) / egress 授权 | `initial_scope.go` `goal_gate.go` `target_egress_grant.go` `task_egress.go` `egress_denials.go` `egress_guard_export.go` `target_ban.go` `target_fingerprint.go`(929) | 是（红线，不可弱化） |
| 资产与发现 | 资产表、公司归属、资产拦截黑名单、标签 | `assets.go`(587) `asset_intercept.go` `task_assets.go` `dto.go`(811，含 `assetLabel`) | 公司簇偏企业 |
| Findings 工作流 | 列表/分组/血缘/批量状态/报告态/CVSS/PoC bundle/复测 | `finding_poc.go`(961) `finding_retests.go` `finding_verification.go`(662) `finding_traffic.go`(526) `findings_groups.go` `bulk_*`(在 server.go) | 部分（PoC/复测有用，report_state 偏合规） |
| 探索图 / 活动流 / 广播 | 图、节点、intent、活动历史 + 进程内 pub/sub + SSE | `broadcast.go`（SSE handler 在 `server.go:4725/5083/4630`） | 是 |
| 流量证据 | 查询/删除/HAR 导入导出/replay/rewrite/tamper hooks/会话/ingest | `traffic_har.go` `traffic_ingest.go` `traffic_sessions.go` `traffic_rewrite.go` `traffic_hooks.go` `traffic_retention.go` `stream_evidence.go` `native_http_receipt.go` | 是（CTF 关键） |
| 浏览器 | 共享 Chromium 人机接管、CDP 代理与 token、按任务的浏览器代理策略 | `sharedbrowser.go`(1547) `sharedbrowser_cdp*.go` `sharedbrowser_guard.go` `browser_proxy.go`(570) | 是 |
| 复测 / 净室回放 | 独立会话复现证据、绑定交换重放、防提示词泄漏 | `clean_room.go`(664) `clean_room_replay.go`(604) | 有用但重（默认 `ARTEX_CLEAN_ROOM_RETEST` 关） |
| 上传与工作区 | 分片上传、聊天附件、文件管理器（os.Root 锚定）、草稿转正 | `chunkupload.go`(1314) `chatupload.go` `workspace.go`(1017) `pathconfine.go` `draft_promote.go` `skill_zip.go` | 是 |
| Agent 控制台 | agents/prompts/wrapup/visibility/triggers + 调度器 + 触发队列 | `server_mgmt.go`(3541) `triggers.go` `scheduler.go` `conversations.go`(949) `orchestration.go`(1826) `platform_tools.go`(528) | 部分 |
| 工具与 MCP | tools 表 CRUD、自定义工具执行器（沙箱/密钥掩码）、MCP 连接与懒加载 | `customtool.go`(2287) `mcpdiscover.go` `mcp_lazy.go` `mcp_sandbox.go` `fact_input_schema.go` | 是 |
| LLM 配置与池 | profile CRUD、失败转移池、熔断、重试策略、上下文遥测 | `task_llm.go`(1070) `llmpool.go`(488) `llmretry.go` `llm_affinity.go` `llm_context.go` `llm_policy_preview.go` `llm_credential_route.go` `stall_escalation.go` | 部分（CTF 通常 1–2 个 profile） |
| OOB / DNSLog / SSRF 验证 | 带外回调监听与工具、Interactsh 兼容平台、payload 目标 | `oob.go` `dnslog.go`(777) `dnslog_oob.go` `ssrf_verification.go` | 是（CTF 极有用） |
| 执行隔离与进程 | 启动自检、uid/gid drop、NO_NEW_PRIVS、Bash shim、kill switch、私目录 | `isolation*.go` `execpriv*.go`(933) `sandbox.go`(480) `sandbox_release.go`(604) `killswitch_*.go` `execenv_unix.go` `datadir_private*.go` `sync_dir*.go` | 是（红线） |
| 交付物与报表 | Markdown 报告、findings 导出（md/csv/json/md-zip）、evidence 暂存 | `server.go:6212` `server.go:3624` `finding_traffic_export.go` | 偏企业合规 |
| 归档（含 S3） | 冷任务打包、本地/S3 双路径、恢复、outbox 日志 | `task_archives.go`(839) `task_archive_package.go`(1104) `task_archive_commit.go` `task_archive_remote.go` | 偏企业（P4 保留待审） |
| IM 出站推送 | 通知通道 CRUD、realtime/digest 投递、掩码 | `notifier.go`(740) `notify_api.go`(527) `notify_settings.go` | 运营件，CTF 低频 |
| IM 入站桥 | Telegram 长轮询、任务命令、远程审批按钮（nonce） | `chatbridge.go`(553) `chatbridge_api.go` `chatbridge_approvals.go`(659) `chatbridge_commands.go` | 运营件，CTF 低频 |
| 探索策略/研究件 | 覆盖前沿、PUCT 排序、假设锦标赛、lessons/RSI、JEPA 世界模型、dreamer 提案、停滞/噪声/分流 | `coverage_frontier.go` `puct.go` `tournament.go` `lessons.go` `jepa.go`(481) `dreamer*.go`(≈1200) `stagnation.go`(672) `noise.go` `triage.go` `seed_grace.go` | 多数偏 benchmark/企业 |
| 平台杂项 | 健康/就绪、构建信息、日志汇聚、静态资源、更新检查、side questions、聊天提及、遥测 | `ready.go` `buildinfo.go` `logsink.go` `webui_assets.go` `update_check.go` `side_questions.go`(704) `chat_mentions.go` `tool_usage*.go` `skill_usage.go` `skill_gaps.go` | 杂 |

---

## 3. 关键入口与核心 handler

**进程入口**：`cmd/artex/main.go:320` `server.NewManager` → `:360` `server.New` → `:364` `http.Server{Handler: srv.Handler()}`。默认监听 `127.0.0.1:8787`（`-addr`），MITM 代理 `-proxy :8788`。

- `server/server.go:278` `New(...)` — 唯一 Server 构造点：读/生成 JWT key、建 Engine、wire prompt/wrapup 覆盖、起共享浏览器、`wireAgentAugment`/`wireTools`/`seedPrompts`、起 scheduler/notifier/chatbridge/archive worker、恢复任务运行时。所有跨包依赖都在这里接线。
- `server/manager.go:626` `NewManager(dir, proxyAddr)` — 开 PostgreSQL、资产库、MITM 录制代理、`intercept.New(pg)`、rewrite/tamper hooks、SOCKS5 监听；`Manager` 是 server 侧唯一持有 DB/traffic/interceptor 的对象。
- `server/routes.go:23` `Server.handle` — 路由注册唯一入口；`p == 0` 直接 panic，所以"忘了给权限"不可能上线。
- `server/routes.go:43` `requirePerm` — 在鉴权之后按 `mux.Handler(r)` 命中的 pattern 查权限表；未登记 pattern 一律 403（防止有人用裸 `HandleFunc` 绕过）。
- `server/server.go:1278` `apiRoutes()` — 345 条路由的主表（其余 3 处：`sharedbrowser_api.go:25`、`side_questions.go:368`、`finding_traffic.go:190`）。
- `server/server.go:1661/1668` `Handler()` / `handlerFor()` — 生产 handler 树（见第 5 节链）。
- `server/intercept.go:434` `interceptDecide` — 人在环审批的 server 侧唯一决策点（批量版 `:518`，"始终允许" `:593`）。
- `server/ask_operator.go:39` `toolAskOperator` — 注意它**不是 HTTP 路由**，而是经 `platform_tools.go:24` 注入 worker 的工具；HTTP 侧的续跑入口是 `intent_intervention.go:38 sendWorkerMessage`（路由 `POST /api/tasks/{id}/intents/{iid}/messages`）。
- `server/traffic_ingest.go:29` `ingestTraffic` — 浏览器扩展把真实流量灌进证据库的唯一入口（`POST /api/traffic/ingest`）。
- `server/engine.go:2101` `startClaimHeartbeat` / `:2063` `claimSweepLoop` — runner/intent 交互核心：worker 认领 intent 后按间隔续租（`db.IntentClaimTTL`），被抢或租约到点即以 `agent.AbortWorkClaimLost` 取消本地 run；沙箱 runner 侧是 `sandbox.go:21` 的 `SandboxClient` 接口（Health/Exec/CancelExec/Kill/Delete）。
- `server/assembly.go:49 SetToolAugment` / `:436 SetToolResolve` / `:382 seedPrompts` — server 反过来定义 agent 能看到哪些工具/提示词的钩子点。

---

## 4. 与其他模块的交互

```
web/ (Next.js 静态导出)
  ├─ lib/api-fetch.ts: 所有调用走 /api/*，Bearer only（Authorization 头）
  ├─ proxy.ts: artex_token cookie 只用于客户端路由守卫，从不作为服务端会话
  └─ 生产：web/out → server/webui/dist → webui_embed.go(-tags embedui)

server/  ── HTTP/SSE ──> 唯一消费者是 web/ 与浏览器扩展(extension/background.js → POST /api/traffic/ingest)
  ├─ db/        343 次 import：一切持久化（tasks/exploration/nodes/activity/assets/
  │             companies/intercept_pending/intercept_audit/user_sessions/settings/
  │             llm_profiles/llm_records/llm_usage/finding_retests/chat_bridge_*/notification_*）
  ├─ agent/     207 次 import：Planner/Worker/MainAgent/Reporter/Retester；
  │             server 用 SetToolAugment / SetToolResolve / SetPromptOverride /
  │             SetFindingTrafficBindingEnabled 把 DB 配置灌进 agent 运行时
  ├─ traffic/    76 次 import：MITM 录制代理 + replay + rewrite + hooks + sessions +
  │             BrowserProxy（按任务的 loopback 代理，HMAC 凭证）
  ├─ sandbox/    70 次 import：artex-runner HTTP 客户端（Exec/Kill/Delete/Health）、
  │             EgressPolicy/Landlock、egress 审计日志 tail（task_egress.go）
  ├─ intercept/  60 次 import：Interceptor 拥有 pending 队列与 DecideBeforeRelease，
  │             server 只做 CRUD/决策 HTTP 门面 + ctx 注入（engine.go WithTargetScope）
  ├─ notify/     10 次：出站通道实现；server/notifier.go 是投递循环
  ├─ chatbridge/  8 次：入站长轮询与按钮回调；server/chatbridge_*.go 是 runner+API
  ├─ guard/ egress/ llmrec/ llmpool/ llmpolicy/ evidence/ sidequestion/ oob/ mcphttp/
  │   archivestore/ report/ cvss/ jepa/ enrich/ config/ telemetry/ landlock/ wire/ sourceintel/ knowledge
  └─ server/perm: 内部子包，只被 routes.go 与 handler 注册用

cmd/artex-mcp-server 不 import server 包（除集成测试）：它按 ARTEX_URL 反向打 HTTP API。
```

传输方式：**只有 HTTP/JSON + SSE**。没有任何 WebSocket API 路由；唯一的 WebSocket 是共享浏览器内部的 CDP 代理（`sharedbrowser_cdp_proxy.go`，只监听 `127.0.0.1:0`，不进主 handler 树）。live 数据 = 进程内 `Broadcaster`（`broadcast.go:59 Publish`）+ 每个 SSE 客户端订阅；缓冲区满即关闭订阅，客户端带 `Last-Event-ID` 重连后从 DB 补差（`server.go:4725`）。跨模块共享还有两条：直接共享 Go 包对象（Manager 单例持有 DB/traffic/interceptor），以及文件系统（`<data>/tasks/<id>/…`、`traffic/_*`、`transcripts/`、`archives/`、`egress-audit/`）。

**UI 页面 → 路由簇**（源：`web/src/navigation/sidebar/sidebar-items.ts` + 各页对 `api.*` 的引用）：

| 页面 | 主要路由簇 |
|---|---|
| `/login` `/setup` | `/api/auth/status` `/api/auth/login` `/api/auth/init`（public 三条） |
| `/dashboard` | `/api/stats` `/api/tasks` `/api/exploration/findings` `/api/assets/counts` `/api/exploration/tokens` `/api/intercept/pending` `/api/target-gate/posture` + 各资源计数 |
| `/chat` | `/api/conversations*` `/api/chat` `/api/chat/upload` `/api/uploads/*` `/api/{id}/side-questions*` |
| `/function/tasks` `…/tasks/detail` | tasks 全簇（`/control` `/goals` `/constraints` `/scope` `/path-scope` `/target-pins` `/credentials` `/intercept-rules` `/coverage*` `/egress` `/intents/*` `/archive` `/lessons` `/dreamer/*` `/jepa`）+ `/api/exploration/activity*`(SSE) + `/api/agents/*` |
| `/function/findings` `…/detail` | `/api/exploration/findings*`（含 `/groups` `/asset-tree` `/stats` `/export` `/bulk-*` `/{id}/lineage|retests|poc-bundle|verify-replay|traffic*`） |
| `/function/assets` | `/api/assets*` `/api/companies*` |
| `/function/sync` | `/api/sync/scopesentry/*` |
| `/function/workspace` | `/api/workspace/{list,read,write,mkdir,delete,download,upload}` |
| `/function/traffic` | `/api/traffic*`（含 `rewrite-rules` `hooks` `sessions` `import/har` `export/har` `replay` `blob` `stream`） |
| `/function/browser` | `/api/browser/{status,stream,start,control,input}` |
| `/function/commands` `/function/llm-records` | `/api/commands*` `/api/llm/records*` `/api/llm/context/summary` `/api/tokens/*` |
| `/system/llm` | `/api/llm*`（profiles / pool / retry-policy / policy / models / test） |
| `/system/agents` `…/detail` `/system/tools` `/system/mcp` `/system/skills` | `/api/agents*` `/api/tools*` `/api/mcp*` `/api/skills*` `/api/visibility/*` |
| `/system/intercept` `…/assets` `…/approvals` | `/api/intercept/{rules,pending,history,task,judge,tool-config}` `/api/asset-intercept/rules*` `/api/target-gate/*` |
| `/system/notify` `/system/chat-bridge` | `/api/notify/*` `/api/chat-bridges*` |
| `/system/logs` `/system/settings` | `/api/logs*`(SSE) `/api/settings*`（含 `dnslog` `ssrf-verification` `noise` `python/detect` `global-proxy/test`）`/api/proxy-pool*` `/api/sandbox/worker-memory-profiles` |

---

## 5. 安全边界要点（现状，改动需所有者批准）

**中间件链**（`server.go:1668`）：
`securityHeaders → limitRequestBody → ["/api/"] → cors → requireAuth → requirePerm → handler`；非 `/api/` 走 `consoleHeaders → webuiHandler`（静态资源，公开，无鉴权）。

1. **权限登记强制**（`routes.go:23`、`:43`）：注册无权限 → panic；命中未登记 pattern → 403。当前只有 `Public` / `Authenticated` 两级，无角色/多用户（`perm/perm.go` 注释明说）。**单 operator 模型**。
2. **Public 面**（7 条）：`GET /api/auth/status`、`POST /api/auth/{init,login,change-password,logout}`、`GET /api/health`、`GET /api/ready`。其中五条挂在 `/api/auth/` 前缀下被 `requireAuth` 豁免，因此 `authChangePassword`(`auth.go:1165`) 与 `authLogout`(`:1249`) 必须自己再 `authenticate` —— 现状确实各自调了。`requirePerm`(`routes.go:43`) 对 `Authenticated` 路由会在 `requireAuth` 豁免的 wildcard 命中处（如 `GET /api/{kind}/items` vs `/api/auth/items`）自己再解析一次 principal，所以不存在"前缀豁免即匿名放行"的洞。
3. **会话与密钥**：只认 `Authorization: Bearer`（`extractToken`，`auth.go:782`），**cookie 永不是会话**（`auth.go:768` 注释 + `csrf_test.go TestCookieIsNeverASession`）。JWT HS256，`iss=artex`/`aud=artex-api`/必带 `jti`+`exp`（`signSessionJWT:225` 拒绝无 jti/sub 的新 token）。密钥 `loadOrCreateJWTKey`(`auth.go:96`) 从 `ARTEX_JWT_KEY_DIR`（Docker 里的 `/app/keys` 卷）读/生成，目录强制 0700、文件 0600、长度 ≥32、**从不覆盖**；会从 `dataDir`、`config.BaseDir()` 迁移旧 key —— 关键点是密钥不在可浏览的 workspace 根。`auth_epoch`：`auth.password_version` 计数 + token 的 `pwd` claim；改密在同一事务里 `RotatePassword` + 撤销该用户所有 session（`auth.go:1231`），旧 token 立即失效（`auth_epoch_test.go TestPasswordVersionClaim`）。DB 读失败一律 fail closed：`pwdUnreadable` 时**所有** token 被拒（`auth.go:304`），`authStatus`/`authInit` 读失败回 503 而不是 `initialized:false`（`auth.go:881`、`auth_epoch` 测试）。
4. **暴破与限流**：`login_limit.go` 按客户端桶（不是账号桶，避免被人故意锁死管理员），`loginMaxAttempts=10`、最长封 15min、上限 10000 桶；`clientIP` 只在 `ARTEX_TRUSTED_PROXIES` 命中时才回退 `X-Forwarded-For`（`login_limit.go:541`）。改密另有一套按 IP + `tok:<token>` 双桶（`auth.go:1272 passwordChangeWait`）。
5. **CORS / CSRF**：`cors`(`server.go:6303`) 只在 Origin **严格等于请求 host:port** 或"双方都是 loopback"时回显；不信任 `Sec-Fetch-Site`（`originMatchesRequest:801`）。配合 Bearer-only 会话 = 无 cookie CSRF 面。CDP 代理另有自己的 Origin 检查且要求同源单值（`sharedbrowser_cdp_proxy.go:66`）。
6. **安全响应头**：`security_headers.go:15` 全局 `nosniff`、`Referrer-Policy: same-origin`、`CSP: frame-ancestors 'self'; img-src 'self' data: blob:`（HTTPS 下加 HSTS）；`ARTEX_FRAME_ANCESTORS` 显式配置时改 CSP 并**省略** `X-Frame-Options`。`/api/target-gate/posture` 在鉴权前就 `no-store`（`server.go:1677`）。
7. **请求体上限**：`limitRequestBody`(`server_mgmt.go:151`) 非 multipart 统一 JSON 上限（413 由 `bodyLimitWriter` 重写），multipart 用上传上限；分片上传 `maxChunkSize=32MiB`×`maxChunkCount=4096`、聊天附件 `maxChatUpload=512MiB`。
8. **SSE 持续鉴权**：每个事件与 keep-alive 都重跑 `sessionOK`（`auth.go:287`；用在 `server.go:4678/4716/4812/4837`、`side_questions.go:668`、`sharedbrowser_api.go:187`），被撤销的会话会立刻断流。token 只从 header 取，URL 里永不带凭证。
9. **审批门（人在环）**：真正的阻塞在 `intercept` 包内（agent 工具的 PreToolUse hook）；server 侧强制点是 `intercept.go:434 interceptDecide` → `s.m.interceptor.DecideBeforeRelease(id, allow, approver, clientIP, txHook)`，approver 取自 `requestPrincipal`（`auth.go:760`），审计写入 `intercept_audit`。`allow_egress` 只在 decision==allowed 且 taskID>0 时在同一事务 `grantPinnedTarget`（`target_egress_grant.go:75`），denial 忽略该旗标。批量版 `:518` 上限 100 条、逐条独立。`interceptAlwaysAllow`(`:593`) 生成 argv allow 规则但**当前请求仍留在 pending**。`wireInterceptReviewer`(`intercept.go:38`) 把 LLM 兜底裁判接到 interceptor 上（"judge" lane 记账）。**Turbo 模式**在任务创建时定义：审批请求自动通过并记 `turbo` 为决策者，但注释明确它"不改变 target_gate、block 规则或 sandbox egress"（`server.go:2467`）。
10. **ask_operator 的边界**（`ask_operator.go`）：图片必须落在本 run 目录内（`os.Root` 锚定 + 逐段 Lstat 拒 symlink + `SameFile` 复核 TOCTOU + 非 regular 拒 + 10MB 上限 + 随机不可预测目标名 `O_EXCL`）；问题文本里出现的**非目标 host** 会被 `targetDerivedHosts` 抽出并作为 `target_derived_hosts` 展示给 operator（审计 F12，防目标内容诱导把审批打到别的站）。
11. **远程审批（IM 桥）**：按钮带一次性 nonce，DB 只存 SHA-256，消费与校验同一条语句 + 校验 `config_version`（`chatbridge_approvals.go:163 bridgeApprovalPress`）；`share_text` 关时不外发自由文本；**看不到完整决策依据就只给 Block 不给 Allow**（`:213 approvalMessage`）。这是 fork 里最容易因"图方便"被改坏的一块。
12. **scope / target gate 的 server 侧强制点**：`POST /api/tasks/{id}/scope`(`server.go:3200`) → `AddOperatorScopeWithPort`（只有 operator 输入才提升为 egress 授权；`company_scope_operator_approval_test.go` 直接证明 agent 侧 `add_company_scope` 不会被当成 operator 再批准）；`/path-scope`(`server.go:3277`) 的批准行由 artex-runner 翻成 worker 的 Landlock 策略；`/api/target-gate/exemptions`(`intercept.go:716/731`) 是全局豁免表，带 digest + 变更历史 + approver，**写它等价于扩面**；派生豁免（LLM 网关、搜索后端、panel 代理）只读、由配置算出（`manager.go:1538 targetGateEndpointsContext`）。`goalGateCheck`(`goal_gate.go:30`) 在创建时要求 goal 必须点名 target，否则 400；`seedInitialOperatorScope`(`initial_scope.go:205`) 只从 operator 手打的 goal 播 exact-host 行。`sandbox=required` 时 `sharedBrowserAllowedInSandbox`(`assembly.go:647`) 还要 target_gate 开或显式代理才挂浏览器。
13. **密钥掩码与不出库**：`notify.MaskedPrefix` 统一用于回显（settings 的 `global_proxy`/`web_search_proxy`/`proxy_check_url`、proxy-pool 地址、自定义工具的 header/body/env、task credentials）；`keepIfMasked`(`server.go:5417`) 让"原样回传"保持旧值。`GET /api/settings` 只回 `*_key_set` 布尔，绝不回 key 本体（`server.go:5220 settingsPayloadContext`）。`env_scrub.go` + `envseal*.go` 在读完启动配置后抹掉进程 env 与 `/proc/<pid>/environ`。`traffic_ingest.go:75 rejectIngestedExchange` 丢弃会带上调用者 JWT 的交换，防止 admin token 落到 `exchange_bodies`/全文索引。
14. **文件面**：`workspace.go` 与 `pathconfine.go` 用 `os.Root` 锚定 + 拒绝 nlink>1 的硬链接（`workspace_linkcount_unix.go`）；`workspaceDeniedPrefixes`(`workspace.go:413`) 屏蔽 `traffic/_ca`（MITM CA 私钥）、`_index`、`_blobs`、`archives`、`egress-audit`、`transcripts`、`jepa` 等内部子树。

> 与文档一致性：`docs/ARCHITECTURE.md:111` 说"~270 routes"，**实测 `s.handle(mux, …)` 345 条**（非测试文件），文档已低估；其余（`engine.go` 的 Run、`traffic_retention.go` 的 `DeleteOlderThan`、`principal.go` 的 approver 规则）与代码相符。

---

## 6. CTF 视角

**直接有用（保留并前移）**

- 任务/intent 控制与活动流：`/api/tasks/{id}/control`、`/intents/{iid}/{control,messages,rerun}`、`/api/exploration/activity*` + SSE —— 单人打 CTF 的"看住 agent"的主界面。
- `ctf_mode.go` 的 5 个分支点（`server.go:2646` 跳 goal 分解、`engine.go:1534/2402` 打 CTF 标记、`engine.go:2964` 关 stateful lease、`stagnation.go:273` 关停滞告警、`conversations.go:690` 不自动跑 reporter）+ `seed_first_intent` / `bootstrap_grace_seconds`（`docs/ctf-mode.md`）—— 这正是本 fork 的既有 CTF 抓手，`ctf_mode_test.go TestCTFTaskKeepsTheTargetGateAndSecrets` 显式断言它**不碰** target gate。
- 证据链：`/api/traffic*`（HAR 导入导出、replay、rewrite、tamper hooks、会话）+ finding↔traffic 绑定（`finding_traffic.go`）+ `poc-bundle`/`verify-replay`（`finding_poc.go`）——CTF 交 flag/写 writeup 直接要。
- 共享浏览器 + `ask_operator`：验证码/OTP/2FA 的人工接管（`sharedbrowser.go`、`sharedbrowser_api.go`）。
- OOB / DNSLog（`oob.go`、`dnslog.go`）：盲 SSRF、XXE、外部带外验证在 CTF web/pwn 里是刚需。
- 工作区文件管理 + 分片上传：把脚本、词表、二进制塞进 task 目录。
- skills / tools / mcp / agents CRUD：把 CTF 题型的套路固化成 skill。
- `logs`、`ready`、`health`、`buildinfo`：Docker 里排障用。

**偏企业渗透 / 合规 / 运营，可考虑精简**

- `notify*`+`notifier.go`（3252 行含测试）：IM 推送 + 摘要/digest 投递。
- `chatbridge*`（3727 行含测试）：Telegram 运营与远程审批按钮（若精简，注意第 5.11 条的边界设计成本已经付掉了）。
- `task_archive*`（5202 行含测试）+ `archivestore` S3 路径 —— 对应 PLAN 的 P4：**保留功能但只留 local 路径**能砍掉 `task_archive_remote.go` 与 aws-sdk 依赖，波及 `GET/POST /api/task-archives*` 与 `cmd/artex-archive-check`，须所有者点头。
- `companies` / `company_scope` / `reattribute` / `/api/sync/scopesentry*`（ASM 资产映射）：CTF 无"客户"概念，但注意 **company scope 是当前 egress 提升的合法来源之一**，删之前要确认 `target_egress_grant` 路径不受影响。
- coverage 全簇（`/api/tasks/{id}/coverage*`、`coverage_frontier.go`、`CoverageProfile/RiskClasses`）：Active-SLAM 面向大范围资产覆盖度审计。
- 研究/benchmark 件：`jepa.go`、`dreamer*.go`、`lessons.go`(RSI)、`puct.go`、`tournament.go`、`triage.go`、`task_outcome.go`、`tool_usage_otel.go`、`noise.go`、`stagnation.go` —— 大多可关/可移，且 `docs/PLAN-ctf-focus.md:96` 已把 `jepa/` 列为移出候选。
- 报表交付：`GET /api/report`、`/api/exploration/findings/export`（md/csv/zip）、`report_state`/CVSS 字段、`finding_verification` 的 verified 态机 —— 面向甲方交付物；CTF 只需 PoC bundle + flag。
- LLM 运维面：`llmpool` 失败转移 + 熔断 + `stall_escalation` + `task_llm.go` 的 chain/rotate + `llm_retry_policy`，CTF 单模型场景基本用不上。
- `proxy_pool.go` / `proxy_check.go` / 全局 egress 代理轮转：企业出口治理。
- `target_fingerprint.go:35` 的 `fingerprintCTFConsoleRe` 里出现 `gablewrick`、`bb arena` 这类**具体 benchmark 靶标名**（`target_fingerprint_test.go:429`）——这是上游为某 benchmark 调出来的启发式，属于"看起来像 CTF 其实是特定靶机适配"的代码，值得单独决定去留。

**与 docs/PLAN-ctf-focus.md 的关系 / 冲突**

- 一致：P1（词表）在 server/ 无残留引用（`/opt/wordlists` 只出现在 agent/skills/sandbox）；P2（Docker-only）后 `webui_embed.go` 的 `-tags embedui` 仍是唯一面板入口，`webui_stub.go` 只在本地开发用。P3（目录归置）若把 `chatbridge/`、`notify/` 移走，server 侧的 `chatbridge_*.go`、`notify_*.go`、`notifier.go` 是必须同步移动的耦合点——本笔记第 4 节的 import 计数就是改名的工作量。
- 冲突风险：PLAN 的红线（`:123`）与本目录代码现状**方向一致**（Turbo/CTF 模式都不动 gate），但要警惕后续"为了 CTF 方便"把 `target_gate` 默认值改 OFF 或把 `/api/target-gate/exemptions` 做成免审批；第 5.12 条列出的就是不能被顺手改的点。
- 建议记录：本目录里**没有**"CTF 专用 API"，CTF 化主要靠 (a) 新任务的默认值与 UI 精简、(b) 删运营/合规簇、(c) 强化 flag/evidence 的绑定，而不是新增边界。

---

## 7. 疑问与值得深入的点

1. **权限模型只有两级**（`perm/perm.go` 注释"更细的权限随用户与角色到来"）：是否存在计划中的多用户？若 CTF 是单人用，`/api/assets`、`/api/workspace/*`、`/api/traffic/ingest` 这类"任何已登录会话即可读写全量数据"的现状可以接受，但要显式写进设计。
2. **`requireAuth` 的路径前缀豁免 + wildcard pattern 的组合**是 `routes.go:37` 明确讨论过的风险面（`GET /api/{kind}/items` 会命中 `/api/auth/items`）。现在生产路由表里没有这种 wildcard + `/api/auth/` 同形的组合，但**新增路由时必须复查**；建议加一条测试断言"public 集合恰为这 7 条"。
3. **legacy token 路径**（`legacyTokenOK`、`auth.legacy_tokens_refused`、`auth.legacy_tokens_cutoff`）：这个 fork 从没见过旧部署，能否直接删掉整条 legacy 分支（同时删 `sessCache.legacyUser`）？它增加鉴权复杂度却不产生价值。
4. **Turbo 自动放行与 CTF 的默认组合**：`turbo` 默认值与 `target_gate` 默认值（"有 company_ids 或 intercept_rules 时默认 ON"）在 CTF 建任务表单里如何呈现，需要跟 web/ 对一遍；CTF 场景大概率希望 turbo 开、gate 关，但 gate 关属红线改动。
5. **`/api/traffic/ingest` 信任边界**：它接受扩展上报的任意 URL/头/体入库，只靠"panel-origin 排除 + caller token 排除"。是否会被目标页面构造出污染证据库的内容（伪造 header/巨大 body 绕过截断路径）值得单看 `traffic.ExternalExchange` 的入库校验。
6. **`archivestore` 在 server 侧的耦合面**（`task_archives.go:43`、`task_archive_remote.go`、`server.go:244`）：P4 要"优化第一步"，具体需要量化的就是这里——若只保留 local，可删约多少行、`/api/task-archives*` 的哪些分支会变冗余。
7. **345 条路由 vs 文档 270 条**：`docs/ARCHITECTURE.md:111` 已过时；顺带值得产出一份"路由簇 → UI 页面 → 是否 CTF 需要"的机器可读清单（本笔记第 2/4 节是底稿），作为 P3 精简的验收基线。
8. **`clean_room` 与 `finding_poc` 的 verify-replay 都要出站打到靶标**（`clean_room_replay.go:341 replayAllowed`、`finding_poc.go:597 checkVerifyReplayBlockRules`）：复测流量同样过 gate，但它在"任务已结束、worker 已释放"的上下文里跑，scope 来源与 `parseRetestTaskID`(`browser_proxy.go:131`) 的假任务 id 约定值得再确认一遍不会被 CTF 精简时改坏。
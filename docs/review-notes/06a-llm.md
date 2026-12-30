# 06a 模型接入层审阅（llmpool / llmpolicy / llmrec / jepa / jepa_service / mcphttp / openapi / knowledge / enrich / ghidra）

> 只读审阅，范围限于上述 10 个目录。结论以代码为准，文档仅作参考。仅审阅文件，未做任何写操作（除本笔记）。

## 1. 一句话总述

模型接入层是面板到 LLM 供给方的“传输 + 治理”层：`llmpool` 把多个 `llm_profiles`（不同厂商/模型/key）编成故障转移链与熔断器，`llmpolicy` 提供厂商兼容性/配额/缓存亲和判定，`llmrec` 统一记账（token 用量、上下文尺寸、可选全量请求响应录制与 OTel span）；`jepa`/`jepa_service` 是**默认关闭的可选“世界模型”sidecar**（对 HTTP 响应结构做预测打分，只在 active 模式下对自己发起的 WebFetch 做一次拦截、并对验证过的意外生成建议性提示）；`mcphttp` 是远程 MCP 客户端（含 SSRF 拨号护栏）；`openapi`、`knowledge`、`enrich`、`ghidra` 是供 agent 工具/规划用的端点解析、内嵌安全知识库、资产富化与 Ghidra 逆向 sidecar 客户端。

## 2. 目录 → 作用表

| 目录 | 作用/输入输出 | 体量 | CTF 是否核心 |
|---|---|---|---|
| `llmpool/` | `llm.Provider` 装饰器：多 profile 故障转移链（`Pool`）、进程级熔断/冷却 `Registry`、每 profile 并发上限 `ProfileLimits`、错误分类与 429 Retry-After 解析。输入请求，输出流/消息；失败自动切下一个 profile | 4 源码 + 8 测试 | **是**（模型可用性核心） |
| `llmpolicy/` | 端点策略解析：已知厂商（10 条表）的 session 头 / prompt_cache_key / session 恢复；额度耗尽分类（→402/故障转移）；`refusal`/`content_filter` 停因判定；Anthropic `between_tools` thinking 兼容重试识别 | 4 源码 + 4 测试 | 是（健壮性）；厂商表属可精简的企业/MaaS 适配 |
| `llmrec/` | `llm.Provider` 录制装饰器：`llm_usage`（始终写，无正文）、`llm_context`（默认开，仅尺寸元数据）、`llm_records`（开关 `llm_record` 时写完整 prompt/消息/回复/thinking/原始 HTTP 往返）；OTel GenAI span；ctx 回调（预算、按 profile 用量、停因） | 4 源码 + 7 测试 | 是（可观测/调试）；`llm_context` 可减 |
| `jepa/` | 世界模型接入（Go 侧）：客户端、引擎（队列、熔断、归档、提示/拦截）、响应结构指纹 `Shape`/`Observation`/`Action` 编码、归档 sink、配置。**JEPA 默认 off，不启用时面板不调用服务** | 11 源码 + 10 测试 + 5 wire fixture | 否（可选评分器）；但 `ShapeOf` 被 traffic/wire/stagnation 复用，需先解耦 |
| `jepa_service/` | 独立 Python（PyTorch）sidecar：`serve.py` HTTP 推理（Bearer 常量时间校验）、`model.py` safetensors 检查点、`train.py` 离线训练、`fetch_weights.py` 一次性 HTTPS+SHA-256 下载、`features.py` 特征化；uv/pip 锁文件 | ~6 py 源码 + 测试/锁/README | 否（随 JEPA） |
| `mcphttp/` | 远程 MCP 客户端：Streamable HTTP（POST JSON-RPC，JSON 或 SSE 响应）与旧版 SSE（GET /sse + POST /message）；适配为 `mcp__server__tool`；SSRF 拨号护栏（拒回环/链路本地/云元数据，`ARTEX_MCP_ALLOW_LOCAL` 仅放行回环） | 2 源码 + 11 测试 | 视情况（CTF 用 MCP 才有用） |
| `openapi/` | OpenAPI 3.x / Swagger 2.0（JSON/YAML）安全解析为扁平操作清单；有字节/节点/深度/操作/字段上限，不打开文件或 URL，外部引用只列出不跟随，展示文本做密钥扫描 | 3 源码 + 1 测试 | 是（API 题/接口枚举） |
| `knowledge/` | 内嵌安全分类包（ATT&CK 706 + WSTG 133 + CWE 956），`knowledge_lookup` 只读工具供 planner/worker 查询引用；无网络、无训练语料/exp | 1 源码 + 数据/NOTICE/README + 测试 | 低（小而轻，可保留） |
| `enrich/` | 引擎侧非 AI 资产自动补全：异步 worker 池做 DNS 解析（dnsx）与 HTTP 探测（经录制代理），写回资产图（IP/端口节点、边、`attrs.dns`/`attrs.http`）；受作用域/RoE 约束，DNS 直连且由 `ARTEX_DNS_RESOLVERS` 管控 | 1 源码 + 7 测试 | 中（侦察便利，但因直连 DNS 属边界敏感） |
| `ghidra/` | `ghidra-headless-rest` sidecar 瘦客户端（`ARTEX_GHIDRA_URL` + 可选 `ARTEX_GHIDRA_API_KEY`），上传二进制异步分析，默认 512 MiB 上传/8 MiB 响应上限，禁代理、同源重定向 | 1 源码 + 2 测试 | 中（二进制题用） |

## 3. 关键入口与核心类型/函数

### llmpool
- 链构建（server 侧）：`server/llmpool.go:296 poolChain`、`:322 poolFromProfiles` —— 链首 = 全局 active（或显式绑定 profile，`RankActive`），其余按 priority DESC，`pool_exclude` 排除；`Rank` 相等的组轮转（`llmpool/pool.go:350 rotateGroups`）以摊薄同优先级 key 负载。
- `llmpool/pool.go:132 Stream` / `:240 Complete`：**硬规则**——只有“还没向调用方发出任何事件”才能换 profile（`message_start` 暂存，等首个内容事件才放行）；已输出内容后失败直接上抛。单成员链遇 429/529 做一次抖动退避重试（250–750ms，Retry-After 截断 5s，`:201`）。耗尽返回 `ErrExhausted`（`:45`）。
- `:329 order`：跳过熔断中的 profile 和 `estimateTokens`（粗估 ~3.5 字符/token，`:543`）超出 `WindowTokens` 的成员；全部被过滤时退回链首探测。
- `:418 shouldFailover`：无状态码/401/402/403/404/408/429/413/5xx 换链；400 仅在内容安全拒绝（`:462` 匹配 `cyber_policy` 等）或额度耗尽消息时换链；ctx 取消/超时不换链。
- `llmpool/health.go:56 Registry`：进程级熔断；`State` 含 Fails/RateLimitFails/Trips/OpenUntil；退避阶梯 1m→5m→30m（`:22`），限流阶梯 15s→30s→60s（`:26`，上限 2m），默认瞬态 3 次触发（`:44`），限流 10 次（`:50`），确定性失败（401/402/403/404/额度）首次即跳闸（`isHardFailure`）；`:264 RecordCall` 统一规则（内容拒绝/413 中性，不计健康）。持久化：`server/llmpool.go:26 newLLMHealthRegistry` 异步 `healthSync` 写入 PG，启动恢复未过期冷却。
- `llmpool/limits.go:18 ProfileLimits`：可选每 profile 并发上限（1..64，超出按不限）；`Wrap` 共享同一额度。
- `llmpool/errors.go`：`isRateLimitFailure`（429/529 或 503/传输错误文本）、`parseRetryAfter`（多正则，上限 2m）。

### llmpolicy
- `llmpolicy/policy.go:82 endpoints`（tokenhub/openrouter/fireworks/huawei-maas/opencode/ark/openai 的域名+路径+格式表）、`:98 Resolve`：仅 HTTPS 且主机/路径匹配才给自动 session 头/`prompt_cache_key`；未知端点无自动暗示，但支持手工 `Custom` 头（拒绝 authorization/cookie/host 等危险头名，`:55`）。
- `llmpolicy/quota.go:19 IsQuotaExhaustedResponse`：严格额度/计费识别（明确 402、insufficient_quota 等；RPM/TPM 瞬时限流不算）；`:11 IsQuotaExhaustedMessage`。
- `llmpolicy/stop.go:7 IsRefusalStop`：`refusal` / `content_filter`。
- `llmpolicy/compat.go:233 IsThinkingBetweenToolsError`：识别 Anthropic 型“thinking 必须设 between_tools”的 400 并重试一次（标记防外层重复重试，`:266`）；配套 `:17 HTTPStatus` 供 quota/llmpool 共用。
- 实际使用：`agent/session_affinity.go:99`（按策略注入 session 头、`prompt_cache_key`、按路由轮换会话 ID 以复用 MaaS 缓存）、`agent/provider.go`、`server/task_llm.go`、`agent/compaction.go`、`server/dreamer_background.go`。

### llmrec
- `llmrec/llmrec.go:107 Recorder`（`:126 Wrap`）：`:163 Stream`/`:249 Complete` 包住 provider；`:280 beginCall` 从 ctx 取会话/任务/worker，解析 `exp<N>-<role>`；`:322 finish` 依次写 `llm_usage`（始终，`:353`）、`llm_context`（默认开，`:330`）、`llm_records`（仅录制开，`:335`/`:388`）。
- `llmrec/capture.go:29 Capture`：通过 ctx 挂在 HTTP 传输上（`agent/provider.go:666` 读取）抓**原始线缆字节**；每 attempt 上限 1 MiB、最多 8 次尝试，单/多次响应拼接。
- `llmrec/context_telemetry.go:25 ContextTelemetryEnabled`（`ARTEX_CONTEXT_TELEMETRY` 默认开，显式 0/false/off/no 关）、`:68 MeasureContext` 仅算字节/计数不保存内容。
- `llmrec/otel.go:29 startSpan`：GenAI `chat {model}` span；默认 OTel 关；回复内容需显式 opt-in 且 reasoning 需再加 `ARTEX_OTEL_CAPTURE_REASONING`，prompt 从不导出。
- ctx 回调：`WithUsageSink`（任务预算）、`WithProfileUsageSink`、`WithStopSink`、`WithWorker`（如 intercept judge 记 `worker='judge'`）。

### jepa / jepa_service
- `jepa/config.go:41 FromEnv`：`ARTEX_JEPA_MODE`（off/shadow/active，默认 off）、`URL`、`TOKEN`、`RECORD`、`TIMEOUT`（1ms–1s，默认 200ms）、阈值；token 含 `$(`/`${` 直接启动报错。
- `jepa/engine.go:131 Engine`：读捕获链送来的交换（`:44 Exchange`，队列 128，满则丢弃计数）、归档（`:30 Transition`）、调用服务 `Score/Observe/Advise`（`:386` 前置建议）、熔断（3 次失败/5s）、每任务每面板进程最多 32 次拦截。`jepa/client.go:39 Score`（shift/uncertainty/p_block/p_noop，`:50 Outcome` 含 surprise）。
- `jepa/shape.go:92 ShapeOf`：响应结构指纹（JSON key 路径/类型、HTML 标签路径+掩码标题、文本掩码词、header 名、cookie 名，size/entropy 分桶，64 维 sketch），**不保留任何取值**；`sketch.go/cells.go/canon.go` 分词化与单元特征。
- `jepa/sink.go:30 Transition` + `:79 run`：写入 `<data>/jepa/transitions-YYYYMMDD.jsonl`，目录 0700/文件 0600，256 MiB 分片、不轮转删除，队列满丢行计数。
- 面板接线：`server/jepa.go:72 startJepa`、`:209 observed`（从录制代理 `traffic.Observed` 喂给引擎）、`:247 resolve`（host→任务资产，仅查作用域内、带缓存）、`:297 signal`（写意外账本；active 时写 `KindHint` 节点）、`:361 withJepaAdvisor` + `:386 advise`（仅 `WebFetch`，且需 guard 其他检查先通过；`server/engine.go:2398` 注入）。`db/jepa.go:35 AddJepaCounts`、`:85 RecordJepaSurprise`（迁移 0039 的两表）。
- `jepa_service/src/jepa_service/serve.py:1`：纯推理 HTTP 服务（`/v1/health` 等每个路由都校验 Bearer，常量时间比较；UDS 可选 0600）；`model.py` 只读 safetensors（无 pickle/torch.load，超 512 MiB 拒开）；`train.py` 离线训练；`fetch_weights.py` 独立一次性 HTTPS 下载（≤5 重定向、≤512 MiB、SHA-256 校验通过才改名为检查点，不覆盖已有模型）。

### mcphttp
- `mcphttp/client.go:1` 包说明、`:77 Client`；`New`（Streamable HTTP）/`NewSSE`（旧版）→ 适配为 `mcp__server__tool` 工具；RPC 上限 8 MiB、每服务 100 页工具、默认超时 120s、关闭时 DELETE 会话（5s）。
- 自定义头来自 `mcp_servers.env`（如 `{"Authorization":"Bearer …"}`，DB 中加密，见 §5）。
- `mcphttp/ssrf.go:23 AllowLocalTargetsEnv`、`:54 isBlockedDialIP`、`:104 blockInternalDial`：在 `Dialer.Control` 对实际拨号 IP 检查（覆盖 DNS rebinding/重定向），拒回环、链路本地、组播、未指定、云元数据（阿里 100.100.100.200、Azure 168.63.129.16、AWS/ECS/GCP 的 IPv6 端点）及 NAT64/6to4 转换形式；复用 `internal/managementnet` 与 notify 共享清单；`ARTEX_MCP_ALLOW_LOCAL=1` 只放行回环；刻意清空代理避免绕开拨号钩子。
- 使用方：`server/mcpdiscover.go:25 connectMCP`（HTTP/SSE/stdio 分派）、`server/mcp_lazy.go`（延迟连接）、`server/sync_scopesentry.go`（ScopeSentry MCP 直连）。

### openapi / knowledge / enrich / ghidra
- `openapi/openapi.go:70 Spec` / `Parse`（对恶意文档设限：字节 8 MiB、节点 20 万、深度 64、操作 2000 等，`:23` Limits）；`openapi/tree.go:39 readTree` 安全树解析（YAML 别名也计数）；`openapi/schema.go:25 merge` 合并 allOf/oneOf 等并限制步数。使用：`agent/openapi_ingest_tool.go` 把解析结果喂给任务资产。
- `knowledge/knowledge.go:66 Default`/`Load`（`//go:embed` 三个 JSON），`knowledge_lookup` 工具（`:49` README）；使用：`agent/tools.go`、`agent/knowledge_tool.go`、`report/findings.go`、`server/dto.go`。
- `enrich/enrich.go:1` 包说明、`:51 ARTEX_DNS_RESOLVERS`、`:62 job`、`:74 WithTaskID`；`Engine.ResolveDomain`/`ProbeSite`（`agent/tools_insert.go:196-223` 在资产插入后异步触发）；HTTP 探测经录制代理、受 RoE 约束；DNS 从面板直出（不走代理），按作用域 `lookupAllowed` 过滤。
- `ghidra/client.go:60 FromEnv`（`ARTEX_GHIDRA_URL`/`ARTEX_GHIDRA_API_KEY`）、`:110 New`（禁代理、仅同源重定向、5 次上限）、`:151 do`（Bearer 头）；`agent/tools_ghidra.go` 封装为 agent 工具，未配置时报 `ErrNotConfigured`。

## 4. 与 agent/、server/、db/ 的交互

- **模型调用发起**：任务侧 `server/task_llm.go` 选择 profile（显式任务链 `task_llm_profiles` / 绑定 profile / 全局 active）并组装 `agent.Config`、provider、重试与池；`server/llmpool.go` 决定是否包成 `llmpool.Pool`（全局 active 路径，或绑定回退开关打开时）。`agent/provider.go:729 quotaAwareHTTPClient` 构造 HTTP 客户端（每 profile 的 proxy/base_url/超时/session 头/自定义 UA），`quotaAwareTransport.RoundTrip`（`:647`）负责 session 头、429→402 归一、录制 Capture、请求快照。`agent/session_affinity.go` 在传输层做 MaaS 缓存亲和（session 头、prompt_cache_key、会话 ID 轮换）。
- **录制/用量落库**：`llmrec.Recorder` 包在 provider 外（由 server 用 `llmrec.Wrap` 构造），写 `db` 的 `llm_usage`（始终）、`llm_context`（默认）、`llm_records`（开关）。用量通过 `WithUsageSink`/`WithProfileUsageSink` 回调给 `server/engine_budget.go` 做任务预算，`WithStopSink` 供 `agent/providerstop.go` 识别拒绝停因。记录/用量在任务删除时按 `docs/llm-data-retention.md` 与归档逻辑清理（`db` 的 task archive 可打包转录、llm_records、usage 等）。
- **JEPA 被谁调**：`server/manager.go:635` 启动时读 `jepa.FromEnv`，`startJepa` 建 `jepaLink`；`server/jepa.go:209` 通过 `m.traffic.SetObserver` 挂在录制代理上（仅任务流量、有捕获才可见）；`server/engine.go:2398` 给 worker 的工具守卫 ctx 加 `withJepaAdvisor`；`server/puct.go:177` 在 active 模式读取意外信号调整主机就绪工作顺序；`server/stagnation.go`、`traffic/causal.go`、`agent` 侧不依赖 JEPA 服务但复用 `jepa.ShapeOf` 结构指纹；`db/jepa.go` 存每任务计数/校准与意外账本；API `GET /api/jepa/status`、`/api/tasks/{id}/jepa`（`server/jepa.go:439,453`）。
- **MCP**：`server/mcpdiscover.go`/`mcp_lazy.go`/`assembly.go` 在工具装配与发现时连接 `mcp_servers` 行（stdio 走 `mcp` 包，远程走 `mcphttp`）；`sync_scopesentry.go` 直接用 `mcphttp.Client.Call` 访问 ScopeSentry MCP。
- **enrich**：`server/manager.go:832` 创建 4 并发 `enrich.Engine`，绑定面板录制代理与 sandbox 出口策略；`agent/tools_insert.go` 触发解析/探测；`intercept` 相关测试也在用。
- **ghidra**：`agent/tools_ghidra.go` 直接从 `ARTEX_GHIDRA_URL` 环境取客户端，无 DB 配置。

## 5. 安全边界要点

**密钥与凭据：加载 / 存储 / 传输**
- DB 内静态加密：`db/secrets.go:24` 统一 `secretColumns`（`:80-101`）——`llm_profiles.api_key`/`proxy`/`custom_headers`、`mcp_servers.env`、`task_credentials.password`、`settings` 中 dnslog/brave/tavily/keenable/web_search_proxy/global_proxy/proxy_check_url、`notification_channels.config`、`chat_bridges.config`、`tools.exec`（非系统行）、流量证据头、rewrite 规则、hook 源码等，均为 AES-256-GCM、AAD `table.column`，TEXT 前缀 `enc:v1:`，JSONB `{"__artex_enc":...}`（`:24-35`）。空值保持空，解密失败即报错不原样返回。
- 密钥来源：`db/secrets.go:288 InitSecrets` 按 `ARTEX_SECRET_KEY` 环境变量 → `<keyDir>/secret.key` 文件 → 若库内有密文且无钥匙则拒绝启动；启动时对每列做一次可解密校验（`:322`）；有锁防并发；密钥仅内存持有（`:145` 注释）。`config/config.go:61` 说明 keyDir 默认为 `/app/keys`（容器）并持有 `jwt.key` 与 `secret.key`；`server/isolation_unix.go:90,125` 收紧目录/文件权限为 0700/0600。`.env.example:18` 仅列出可选 `ARTEX_SECRET_KEY=` 变量名（未读取任何 `.env` 实值）。
- 仅环境变量的凭据：`ANTHROPIC_API_KEY`/`OPENAI_API_KEY`/`ARTEX_LLM_API_KEY`/`ARTEX_LLM_CUSTOM_HEADERS`/`ARTEX_LLM_PROXY`/`ARTEX_LLM_BASE_URL`（由 `agent.FromEnv` 读），以及 `ARTEX_ARCHIVE_S3_*`、AWS 系列、OTel header、`ARTEX_JEPA_TOKEN`、PG DSN/密码。`server/env_scrub.go:24-48 ScrubSecretEnv` 在 `New` 读过这些值后、MCP 发现与任务恢复/拉起子进程之前从进程环境 `Unsetenv`，避免子 shell、自定义工具、MCP stdio 子进程继承；`server/isolation_unix.go` 的隔离规格还把 `secret.key`/`jwt.key` 列入子进程不可读。
- 传输：LLM profile 的 API key 由 provider 按所选格式放入请求（Anthropic `x-api-key` / Bearer 等，norma 库负责），`agent/provider.go` 的自定义头/代理从 profile 配置加载；`ghidra` 用 `Authorization: Bearer` 且仅同源、禁代理；`jepa` 每路由 `Authorization: Bearer` 常量时间比对。

**模型出口是否受 egress/审批约束**
- LLM 请求由面板进程直接发往 `llm_profiles.base_url`，使用 profile 自带的 `proxy`（未设则 `transport.Proxy = nil`，明确不回退到 `HTTP_PROXY`/`HTTPS_PROXY`，`agent/provider.go:730-754`）。**未发现模型出口经过任务的 egress-guard / target gate / scope 校验或审批**：base_url、proxy、自定义头是“操作者配置的信任边界”（`llm_profiles` 表），并非每任务目标作用域；任务作用域/target gate 约束的是 worker 对目标的流量（经录制/egress 代理），LLM 端点不在其中。修改 `llm_profiles`（含 base_url/key）属于配置面，按 AGENTS.md 密钥/授权边界改动须所有者批准。
- MCP 远程端点：有拨号级 SSRF 护栏（`mcphttp/ssrf.go`），但**不是权限边界**（注释自述：远程 MCP 配置本身由操作者设置，且修改端点需操作者批准）；`ARTEX_MCP_ALLOW_LOCAL=1` 仅放行回环，元数据/链路本地始终拒绝。
- JEPA：面板→sidecar 只走 `ARTEX_JEPA_URL`（校验为 http(s) 或 unix socket、无凭据/path/query），sidecar 被设计为无任何出站（`docs/jepa.md`、`jepa_service/README.md`）；Compose overlay 放 `internal: true` 的 `jepa-internal` 网、无宿主端口、uid 10002、只读根 fs、drop ALL caps、pids/mem/cpu 限额；权重下载是独立一次性容器且有独立网络策略。
- enrich：DNS 从面板直出（不走录制/egress 代理）是**独立出口边界**，由 `ARTEX_DNS_RESOLVERS`（未设用 `/etc/resolv.conf`；`off` 关闭；或显式列表）控制，并按任务作用域只解析被批准的名字；HTTP 探测经录制代理且受 RoE 门槛。这是 CTF 场景下值得注意的出口。
- ghidra：禁用代理与跨主机重定向，token 只发往配置的 sidecar 源。

**录制数据保留策略**（以代码与 `docs/llm-data-retention.md` 为准，代码为最终依据）
- `llm_records`：默认关（**Recording** 开关 / 设置 `llm_record` 控制；`llmrec/llmrec.go:285-288` 在调用开始时判定，关后已有行保留、在途调用仍可录完）。开启时存 system prompt、消息历史（含工具结果）、工具名/请求参数、回复文本、模型 reasoning、错误详情，以及传输层抓到的原始请求/响应/重试响应体（≤1 MiB/次、≤8 次尝试）。**该表未列入 `secretColumns`，即数据库中以明文存储**——prompt/tool_result 里若含目标凭据会一并落库。任务删除/LLM recording 页可删，独立 chat 的 `conv-<id>` 行不随 chat 删除、需按 session 清理。
- `llm_usage`：**不受录制开关影响，始终写**；仅时间戳、任务/探索 ID、worker、model/profile、状态/延迟、input/output/cache token，无 prompt/回复正文。任务删除后保留用于计费统计。
- `llm_context`：**默认开**（`ARTEX_CONTEXT_TELEMETRY=0|false|off|no` 关）；仅尺寸/计数（system 静态/动态字节、tools 字节、各角色消息字节、tool_result 字节、末消息字节、token 用量），无内容。
- OTel 导出默认关；开启后 span 含 model/会话/任务 ID/token 用量，prompt 从不导出，回复正文需 `OTEL_INSTRUMENTATION_GENAI_CAPTURE_CONTENT` opt-in，reasoning 还需 `ARTEX_OTEL_CAPTURE_REASONING`；错误只记类型不记 provider 原文（可能回显 prompt）。
- 表**无内置按龄过期**：清理依赖 UI 删除/任务删除选项/DB 运维手工操作；`transcripts`、`activity`、`conversation_activities`、`side_question_*`、`noa/`、`server_logs` 等独立存储不受录制开关影响；任务归档/DB 备份/导出 trace 可能保留副本（见 `docs/llm-data-retention.md`）。
- JEPA 归档（`<data>/jepa/transitions-*.jsonl`）：含结构特征 + **主机名与任务 ID**（不含 URL path/header 值/cookie/正文），文档明确“按 engagement data 对待”；目录 0700/文件 0600、非本 uid 或硬链接文件不追加；工作区文件管理器不列出（`server/workspace.go:412`）；任务删除不自动删该归档；默认 `ARTEX_JEPA_RECORD=false`（Compose overlay 显式设 true 才记录）。
- 意外账本/计数表（迁移 0039）随任务删除；surprise 文本仅由类型化字段与固定词拼成（`server/jepa.go:347`）。

## 6. CTF 视角

- **直接有用、建议保留**：
  - `llmpool` + `llmpolicy` 的故障转移/熔断/重试/额度分类/refusal 处理/`between_tools` 兼容：CTF 用同一平台跑多模型求解时是稳定性核心；`llmpolicy` 的厂商亲和表（tokenhub/huawei-maas/opencode/fireworks/ark/openrouter 等）属企业/MaaS 缓存优化，可保留但非必需。
  - `llmrec`：调试“模型为什么这么答”价值高（尤其原始线缆字节与 thinking）；`llm_context` 体积遥测对 CTF 求解无直接帮助，可考虑默认关闭或精简；`llm_usage` 保留作预算/用量。
  - `openapi/`：API 类 CTF 题可直接用（导入 OpenAPI 描述枚举端点/参数），解析器有完整防护，保留成本低。
  - `knowledge/`：内嵌 ATT&CK/WSTG/CWE 台账，给 planner 稳定 ID 引用；约 1800 条、无网络、许可清晰（NOTICE），保留或精简均可，对 CTF 属“锦上添花”。
  - `ghidra/`：逆向/二进制 CTF 题用；无 Ghidra 需求时可随 `agent/tools_ghidra.go` 一起按插件场景移出（PLAN P3 已列 `plugins/ghidra/`）。
  - `enrich/`：CTF 侦采集自动补全（域名→IP、站点探测）有价值；注意其 DNS 直出面板、不走代理的出口语义，若改造应明确是否保留。
  - `mcphttp/`：若 CTF 任务需要外部 MCP 工具（浏览器、协作等）则有用，否则属可选集成；SSRF 护栏与现有 sandbox 永不名单共享 `internal/managementnet`，动它要谨慎。
- **企业灰盒/合规场景、可精简或移出**：
  - `jepa/` + `jepa_service/`：**PLAN-ctf-focus.md P3 已明确候选“plugins/jepa/ 或删——可选世界模型，CTF 用不到”**，与代码事实一致（默认 off、需要录制数千交换后训练、模型是统计评分器且不决定事实/不越权）。注意**解耦成本**：`jepa.ShapeOf` 被 `traffic/causal.go:294`、`traffic/bash_preempt.go:473`、`traffic/recon.go:289`、`wire/attack_v2.go:103`、`server/stagnation.go:271` 复用为通用结构指纹，即使删除 sidecar 服务，这些调用仍需保留 `Shape` 实现或迁移到别处；`jepa_service/` 本身（Python 包 + `docker-compose.jepa.yml` + Helm jepa 段 + migrate 0039 表 + server/jepa.go + API 路由）是完整可拆的一套。
  - `llmpolicy` 的聚合/监控平台专属表、`llm_context` 默认开、录制后按任务归档/保留的合规清理路径，属于运维/合规诉求，CTF 下可简化（但不能改安全边界默认值，须批准）。
- 与 PLAN-ctf-focus.md 的关系：P3 的“特定场景目录移出根目录”把 `jepa/`、`jepa_service/`、`ghidra/` 列为候选（`plugins/` 或删）；本次审阅确认 `jepa` 是可选且默认关闭，移动/删除影响面（compose/Helm/测试/migration/Shape 复用）需要一次性规划。所有涉及安全边界（认证、密钥、egress、授权模型）的调整仍须所有者批准，CTF 不是豁免理由。

## 7. 疑问与值得深入的点

1. **JEPA 去留与 Shape 解耦**：`ShapeOf` 已被 traffic/wire/stagnation 依赖（非 JEPA 服务本身）。若按 P3 删除/移出 `jepa/` 与 `jepa_service/`，是否先把 `Shape`/`sketch`/`canon` 抽成独立内部包（如 `internal/httpfingerprint`）？需要所有者确认归属（`plugins/jepa` 还是删）。
2. **模型出口的审批语义**：LLM `base_url`/`proxy` 目前是操作者配置面、不受任务作用域/egress 约束（`agent/provider.go:729`）。若未来允许非所有者编辑 `llm_profiles`，是否需加审批/出站限制？属授权模型改动，按 AGENTS.md 须先提议批准；本笔记只记录现状。
3. **`llm_records` 明文**：开关打开后原始请求/响应、工具结果在 PG 中明文（不在 `secretColumns`）。CTF 下用户可能把题目凭据喂进 prompt，是否需要对其加密或默认更短保留？涉及密钥/数据保留边界，需批准。
4. **录制默认值与 CTF 体验**：`llm_context` 默认开（设计注释说此前空表导致无法分析上下文）、`llm_records` 默认关、JEPA 归档默认关；CTF 场景是否需要调整默认（例如 debug 面板常开）？
5. **`enrich` DNS 直出**：DNS 查询绕过录制/egress 代理，仅靠 `ARTEX_DNS_RESOLVERS` 与作用域过滤；CTF 无外网/隔离环境下的行为与超时需验证（`off` 模式表现）。
6. **llmpool 链选择细节**：`server/task_llm.go` 中任务级链、绑定 profile、`llm_pool_bind_fallback`、`pool_exclude` 与全局池的交互复杂（约 1000 行），本次只读了前 180 行；文档 `docs/llm-polling-design.md` 与实现是否完全一致值得专门核对（尤其失败升级 `llmFailStreakThreshold=3` 与恢复/重置语义）。
7. **mcphttp SSRF 与 sandbox never-list 的同步**：`mcphttp/ssrf.go` 注释称与 `sandbox/never.go`、Helm 准入清单保持一致并复用 `internal/managementnet`；修改任一处时需跑对应一致性测试，值得在改造清单里标注。
8. **JEPA active 模式对 WebFetch 的拦截**：`advise` 只作用于 `WebFetch`、在 target gate/intercept 之后、单次放行、每任务每进程 32 次上限（`server/jepa.go:386`、`docs/jepa.md`）。默认 active 需谨慎；若 CTF 保留 JEPA，应确认默认 `shadow` 或 `off` 不变。

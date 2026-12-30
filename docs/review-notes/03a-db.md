# db/ 存储层审阅笔记（03a）

> 范围：`/data/ARTEX-CTF/db/`（316 个 Go/SQL 文件，其中非测试 Go 约 110 个，`schema.sql` 1829 行，`migrations/` 54 个 SQL）。
> 审阅方式：只读 grep/read；不构建、不联网；未读取/外传任何真实密钥值。本笔记为唯一写入物。
> 拆分说明：本包仅覆盖 `db/`；`traffic/` 与 `intercept/` 由 r-flow 另出 `03b-traffic-intercept.md`。

## 1. 一句话总述

`db/` 是 ARTEX 的 PostgreSQL 数据源与仓储层：一个 `DB` 包装 `*sql.DB`，启动时执行幂等 `schema.sql` + 版本化 `migrations/`，并承载**资产图**（`assets` 等）、**每任务探索图**（`explorations`/`exploration_nodes`/`exploration_edges`/`exploration_anchors`）、finding/证据、审批与 scope、用户与会话、以及大量支撑特性（LLM 配置、覆盖度、RSI lessons、通知、IM、world model 等）的 CRUD 与事务逻辑。

## 2. 子包 / 表分组 → 作用表

> `db/` 是单包 `package db`，无子包；仅 `db/migrations/` 是内嵌 SQL 目录。体量按非测试 Go 文件行数粗分。

| 表分组 / 文件簇 | 主要表 | 代表文件（行数） | 作用 | CTF 核心 |
|---|---|---|---|---|
| schema/迁移/连接 | `schema_migrations` | `db.go`(1611)、`migrate.go`(458)、`schema.sql`(1829)、`migrations/`(54) | 连接池、启动 DDL、版本化迁移、内置种子（agents/prompts/browser MCP） | 是（基座） |
| ① 资产图（全局 what exists） | `assets`、`companies`、`company_scope` | `assets.go`(1615)、`companies.go`(870)、`company_scope.go`(337)、`asset_dsl.go`(677)、`asset_intercept_match.go`(575) | 企业→域名/IP/子域/应用/服务/端点单表资产库，去重唯一索引、company 归因、资产 DSL 查询 | 是（`assets`）；企业 ICP/company 部分非核心 |
| ② 探索图（每任务 what was tried） | `explorations`、`exploration_nodes`、`exploration_edges`、`exploration_anchors`、`task_constraints`、`activity`、`main_sessions` | `exploration.go`(3157)、`exploration_sources.go`(453)、`digest.go`(302)、`intent_*.go`、`dead_ends.go`、`activity_outbox.go` | 任务推理图（goal/intent/fact/finding/hint/digest 节点+边+锚点）、活动/转录账本、主会话分段 | 是（核心） |
| ③ Findings 与证据 | `findings`、`finding_retests`、`traffic_evidence_snapshots`、`finding_traffic_bindings` | `findings.go`(1445)、`finding_traffic.go`(1045)、`finding_assets.go`(843)、`finding_retests.go`、`finding_better_proof.go`、`clean_room.go` | 漏洞结论、按资产树聚合、证据快照绑定、重测/洁净室复现、机器验证状态 | 是（核心） |
| ④ 命令/目标审批与拦截 | `intercept_rules`、`intercept_pending`、`target_pins`、`target_gate_exemption_log`、`asset_intercept_rules`、`task_intercept_rules` | `intercept.go`(432)、`intercept_detail.go`(254)、`intercept_execution.go`(120)、`target_pins.go`(852)、`turbo.go`(1044) | 工具调用 allow/deny/ask 规则与历史、目标级审批 pin、全局/任务资产拦截规则、Turbo 自动批准 | 是（安全边界） |
| ⑤ Scope / egress / 路径 | `task_scope`、`task_scope_egress`、`task_path_scope` | `task_scope.go`(1740)、`task_scope_egress.go`(200)、`task_path_scope.go`(608)、`initial_scope.go`(181) | 覆盖度用 scope（**注释明确 not enforced**）、operator 批准后冻结的 egress 白名单、Landlock 额外路径授权 | 是（安全边界） |
| ⑥ 任务管理 | `tasks`、`task_categories`、`task_archives`、`task_templates`、`task_relations`、`task_asset_links`、`task_llm_profiles`、`task_credentials` | `tasks.go`(1332)、`task_archives.go`(867)、`task_archives_restore.go`(1146)、`task_assets.go`(433)、`task_path_scope.go`、`task_credentials.go`(208) | 任务生命周期/队列/超时、冷归档与恢复、模板、任务继承、LLM 失败转移链、任务测试账号（密码加密） | 是（归档属 P4 保留） |
| ⑦ LLM 配置与用量 | `settings`、`llm_profiles`、`llm_profile_health`、`llm_usage`、`llm_context` | `config.go`(1185)、`settings.go`(351)、`llm_usage.go`(578)、`llm_context.go`(317)、`llmhealth.go`、`llmretry.go` | settings KV（部分值加密）、模型 profile/密钥、健康检查、token 用量与花费账本 | 是（运行必需） |
| ⑧ Agents / MCP / Tools / 会话 | `agents`、`agent_prompts`、`agent_prompt_vars`、`mcp_servers`、`mcp_tools_cache`、`agent_visibility`、`agent_skill_visibility`、`skill_usage`、`tool_usage`、`tools`、`conversations`、`conversation_activities`、`agent_triggers`、`scheduler_state` | `config.go`、`tools.go`(346)、`conversation.go`(417)、`triggers.go`(346)、`commands.go`(345)、`skill_usage.go`、`tool_usage.go` | Agent 定义/提示词版本、MCP 服务与工具缓存、可见性、工具调用与技能用量、聊天会话、触发器/调度状态 | 是（运行必需） |
| ⑨ 认证/用户 | `users`、`user_identities`、`user_sessions`（migration 0029），settings 中 `auth.password_hash`/`auth.password_version` | `users.go`(376)、`settings.go` | 本地用户+bcrypt 哈希、IdP 身份、服务端会话（jti 撤销/过期）、密码版本失效 JWT | 是（安全边界） |
| ⑩ 通知 / IM | `notification_channels`、`notification_events`、`notification_deliveries`、`chat_bridges`、`chat_bridge_approvals`、`chat_mentions` | `notification.go`(1105)、`notification_delivery.go`(478)、`chat_bridges.go`、`chat_bridge_approvals.go` | finding 推送到钉钉/飞书/企微等（凭证加密）、IM 接入与审批审计 | 否（运营增值） |
| ⑪ 学习/覆盖度/世界模型 | `rsi_lessons`、`rsi_lesson_evidence`、`rsi_lesson_usage`、`coverage_ledger`(+history)、`coverage_frontier`、`coverage_epochs`、dreamer/jepa/puct 表 | `lessons.go`(1368)、`coverage_*.go`(约 2500)、`dreamer*.go`、`jepa.go`(151)、`puct*.go`(约 685)、`tournament.go`(372) | 证据门控经验库、主动 SLAM 覆盖度与前沿、后台反思/世界模型/PUCT 排序 | 否（研究性，可精简） |
| ⑫ 流量改写/抓包钩子 | `traffic_rewrite_rules`、`traffic_tamper_hooks`、`traffic_tamper_hook_versions` | `traffic_rewrite.go`(204)、`traffic_tamper_hooks.go`(329) | 抓包代理改写规则与篡改钩子（matchers/actions/source 加密） | 是（证据/改写链路） |
| ⑬ 其他 | `server_logs`、`side_question_sessions`、`side_question_requests`、`proxy_pool`、`activity_outbox`、`android_frontier`、`cors_verification`、`artifact_loader`、`placeholder_domain`、`nkey`、`like.js` | 同名文件 | 后端日志、/btw 旁问、代理池、活动事件外发、Android 树、杂项工具 | 否（可精简） |

## 3. 关键入口与核心类型

- 连接/启动：`db/db.go:600` `Open(dsn)` → `db/db.go:606` `openWithMigrations`；schema 内嵌于 `db/db.go:36`； advisory lock `db/db.go:80` `withSchemaMigrationLock`（key `7337741001`）；连接池上限 32（`db/db.go:46`）。
- 迁移：`db/migrate.go:301` `applyMigrations`；`db/migrate.go:349` `pendingMigrations`（校验已应用版本/文件名/checksum/依赖）；`db/migrate.go:119` `loadMigrations`；`db/migrate.go:411` `applyMigration`（每个迁移与 `schema_migrations` 行同一事务，失败即停）；编号边界 `lastNumberedMigration = 49`（`db/migrate.go:102`），此后文件名即身份、可用 `-- depends-on: name`（`db/migrate.go:187`）。
- 核心类型：`type DB struct { *sql.DB; ... }` `db/db.go:149`；种子 `seedBuiltins` `db/db.go:717`（内置 goals/planner/mainagent/worker/auto/pentest + 变量目录 + 默认 browser MCP）。
- 探索图仓储：`ExplorationStore` `db/exploration.go:219`（`Exploration(id)` 句柄）；`AddNodeContext` `db/exploration.go:243`（节点+锚点+边同一事务）；`AddNodeWithLinks` `db/exploration.go:249`；`Anchor` `db/exploration.go:413`；`Link` `db/exploration.go:422`；`SetNodeState` `db/exploration.go:431`；节点/边状态机由 `schema.sql:186` `ck_node_kind`/`ck_node_state`、`schema.sql:285` `ck_edge_rel` 约束。
- 资产仓储：`Assets() *AssetStore` `db/assets.go:97`；资产 DSL `db/asset_dsl.go`；company 归因 `db/companies.go`/`company_scope.go`。
- Finding：`RecordFindingTx` `db/finding_traffic.go:553`（事务内写 finding 节点+行+锚点+证据绑定+通知事件盲插）；`RecordFinding` `db/exploration.go` 绑定 → 实际 `db/finding_traffic.go:654`；证据绑定 `InsertEvidenceSnapshotTx` `db/finding_traffic.go:294`、`AddFindingTrafficTx` `db/finding_traffic.go:339`、`TrafficSnapshotID` `db/finding_traffic.go:214`；`GetFindingTraffic` `db/finding_traffic.go:433`。
- 审批/拦截：`InterceptRule` `db/intercept.go:15`、`InterceptPending` `db/intercept.go:36`（含 `DecidedBy`：human/rule/model/system/turbo）；`CreateInterceptPending` `db/intercept.go:112`、`CreateDecidedIntercept` `db/intercept.go:140`、`DecideInterceptPending` `db/intercept.go:135`、`ListPendingIntercepts` `db/intercept.go:180`；`TargetPin` `db/target_pins.go:60`、`ResolveTargetRequest` `db/target_pins.go:394`、`ResolveTargetRequestWith` `db/target_pins.go:415`；Turbo 自动批准 `db/turbo.go`。
- Scope/egress：`TaskScope` `db/task_scope.go`；`task_scope_egress` 读写 `db/task_scope_egress.go`；`TaskPathScope` `db/task_path_scope.go:45`、`Approved()` `db/task_path_scope.go:62`。
- 密钥：`InitSecrets(keyDir)` `db/secrets.go:291`；加密列清单 `secretColumns` `db/secrets.go:79-102`；`secretSettingKeys` `db/secrets.go:106`；`RotateSecretKey` `db/secrets.go:479`。
- 用户/会话：`CreateUser` `db/users.go:143`、`CreateSession` `db/users.go:290`、`RevokeUserSessions` `db/users.go:357`、`DeleteExpiredSessions` `db/users.go:370`；密码版本 `bumpPasswordVersion` `db/settings.go:316`。
- 设置：`GetSetting` `db/settings.go:20`、`SetSetting` `db/settings.go:50`、`SetSettingsAtomic` `db/settings.go:61`。

## 4. 两张图 + finding/traffic/审批 的数据流与表关系

**资产图（全局，"what exists"）**
- 只有一张表 `assets`（`schema.sql:41`），`type` 为 `root_domain|ip|subdomain|app|service|endpoint` 的单行实体，靠多个唯一部分索引去重（`schema.sql:84-92`）；**没有资产边表**，层级由 `domain`/`root_domain`/`ip`/`url`/`port` 字段与查询推导（覆盖度图/资产树在 Go 侧现算，见 `task_scope.go`、`finding_assets.go`）。
- 企业归属：`assets.company_id` + `company_source`（explicit/scope）；`company_scope` 是公司级范围规则；`task_asset_links` 记录任务↔资产来源（`assets.task_ids` 为遗留数组，`schema.sql:723`、回填 `schema.sql:762`）。
- 读：agent 的资产检索/记录工具、server 资产页；写：`db/assets.go` 的 AssetStore（server 与 agent 工具都会调用）。

**探索图（每任务，"what was tried / produced / why"）**
- `explorations`（任务根，`schema.sql:155`）1:1 `tasks.exploration_id`（`schema.sql:568` NOT NULL UNIQUE）。
- `exploration_nodes`（`schema.sql:172`）：`kind` ∈ begin/goal/intent/fact/finding/hint/digest，`payload JSONB`，`priority`、`state`（每 kind 有专属状态枚举）、`origin`（planner/worker/human 等）、`owner`、`blocked_reason`/`delete_reason`、claim 租约字段（`last_heartbeat_at`/`unclaim_token`）、`content_version`/`cold_since_round`（冷摘要）。
- `exploration_edges`（`schema.sql:277`）：`(exploration_id, src_id, rel, dst_id)`，`rel` ∈ `spawns|derived_from|yields|proves|covers`；节点+边由 `AddNodeWithLinks` 同事务写入（`db/exploration.go:258`）。
- 活动/转录：`activity`（`schema.sql:327`）挂 `exploration_id`+`node_id`，含 tool_use/tool_result、token 用量、`main_seg` 分段（`main_sessions`）。
- 写：agent 循环（`agent/` 中 76 个非测试文件 import db）创建节点/边/状态；读：server 面板图/历史查询。
- **锚点（anchor）关联两图的具体实现**：表 `exploration_anchors`（`schema.sql:305`）：`node_id BIGINT → exploration_nodes(id) ON DELETE CASCADE`，`asset_id BIGINT → assets(id) ON DELETE CASCADE`，主键 `(node_id, asset_id)`，只有 `idx_anchor_asset(asset_id)`。写入点：`AddNodeContext` 插入节点后插锚点（`db/exploration.go:294`，先 `checkAnchorAssets` `FOR KEY SHARE` 校验存在性 `db/exploration.go:337`）；`Anchor` 幂等插入（`db/exploration.go:413`）；`RecordFindingTx` 自动把 finding 节点锚到资产（`db/finding_traffic.go:607`）；`AddFindingFollowUpIntent` 复制 finding 锚点（`db/findings.go:610,647`）；`tournament.go:145`。锚点注释说明：资产图全局共享，锚点**不再门控可见性**，仅保留推理脉络（`db/exploration.go:408-411`）。还有一条辅助关联：`findings.asset_ids JSONB`（`schema.sql:1303`，GIN 索引 `schema.sql:1320`）用于按资产查 finding。

**finding / traffic / 审批**
- `findings`（`schema.sql:1291`）：`task_id`、`node_id → exploration_nodes`（kind='finding' 节点）、`vulnclass/name/severity/summary/evidence/report`、`asset_ids JSONB`、`status`（无 CHECK，server 白名单）、`verification_status/poe_level`、`report_state`、`cvss_vector`、`evidence_version`/`report_evidence_version`。
- 证据：`traffic_evidence_snapshots`（`schema.sql:1377`，`id TEXT` 主键、`source_traffic_id`、url/method/status/req_head/resp_head/req_hash/resp_hash/长度、`unreferenced_at` 可归档）与 `finding_traffic_bindings`（`schema.sql:1394`，`finding_id`+`snapshot_id`+`role`+`position`）。写入者：`evidence/store.go:213` 构造 `db.TrafficEvidenceSnapshot`，经 `InsertEvidenceSnapshotTx`/`AddFindingTrafficTx` 落库（`db/finding_traffic.go:294,339`）；`WithEvidenceTx`/`LockFindingEvidenceTx` 提供证据版本串行化（`db/finding_traffic.go:32,248,270`）。`req_head`/`resp_head` 是加密列（`secrets.go:90-91`）。
- 审批：`intercept_rules`（工具/输入匹配规则，`schema.sql:1179`）→ `intercept_pending`（审批/决策历史，`schema.sql:1203`，状态 pending/allowed/denied/timeout，`decision_source` rule/model、`decided_by` human/rule/model/system/turbo、`audit JSONB` 懒加载、`target_key` 目标级审批）。`target_pins`（`schema.sql:1251`）是人工批准的目标 host+port（含批准时解析 IP、`name_only_effective`、撤销历史，**故意无外键以保留历史**）；`target_gate_exemption_log`（`schema.sql:1279`）是豁免名单 append-only 历史。写入：`intercept/` 包调用 `CreateInterceptPending`/`CreateDecidedIntercept`（`intercept/intercept.go:1822,1847`）；server 调 `ListPendingIntercepts`（`server/intercept.go:289`）；目标审批经 `db/target_pins.go` 的 `ResolveTargetRequest*` 落 pin。

## 5. 安全边界要点

- **两套拦截规则**：`intercept_rules` 匹配工具名/tool_input（string/regex/argv，action allow/deny/ask，超时动作）→ 每次命中/待批都写入 `intercept_pending` 作为可审计历史；`asset_intercept_rules` 是全局目标黑名单（八种 kind：exact_/domain_suffix/fuzzy_/cidr），`task_intercept_rules` 是任务级 block/allow（`schema.sql:1461-1513`），匹配逻辑在 `db/asset_intercept_match.go`。
- **审批状态与历史**：`intercept_pending` 记录 pending→allowed/denied/timeout 及 `decided_by`（human/rule/model/system/turbo）；`CreateDecidedIntercept` 记录无需人工的 allow/deny 决策；`target_pins` 的 active/superseded/revoked 与撤销原因（operator/task_deleted/conversation_deleted）保留历史、不级联删除；`target_gate_exemption_log` 只追加。Turbo 自动批准集中在 `db/turbo.go`（`DecidedByTurbo` 常量只由该文件写入）。
- **scope 与 egress 的真实层级**（务必准确，见注释）：`task_scope` 是覆盖度分母/查询过滤，**不是强制拦截**（`db/task_scope.go:5-8`「coverage scope, not enforced」）；真正的 egress 白名单是 `task_scope_egress`（`schema.sql:869-880`），只从 **operator 批准**的 `company_scope`（`approved_by_operator=true`）物化冻结，沙箱代理读该表而非实时公司资产（消费者 `server/sandbox.go:388`、`server/server.go:3187`）；`task_scope.approved_by_operator` 与 turbo 升级规则见 `db/task_scope.go:478-508,661-721`。
- **文件系统授权**：`task_path_scope`（`schema.sql:1811`）记录任务额外路径（read/write），agent 请求默认 pending，需 `decided_by='model'`（LLM 复核）或 human/`approved_by_operator` 才生效（Landlock 由 runner 转发）。
- **用户/认证**：`users`/`user_identities`/`user_sessions`（`db/migrations/0029_users.sql`），bcrypt 哈希、会话按 jti 存行、撤销行保留到过期、身份只按 `(provider_id, subject)` 匹配（不按 email/username 关联，防账号接管）。密码版本/会话失效通过 settings 中 `auth.password_version` 等键管理（`db/settings.go:132-336`）。
- **密钥与凭据落库**：AES-256-GCM，每个值随机 nonce，AAD 为 `"<table>.<column>"`（加密 settings 行为 `"settings.<key>"`）；TEXT 列存 `enc:v1:<base64(nonce||ciphertext)>`，JSONB 列存 `{"__artex_enc":"enc:v1:..."}`；空值保持空；解密失败即报错不原样返回（`db/secrets.go:24-28,160-252`）。密钥来源：`ARTEX_SECRET_KEY` 环境变量，否则 `keyDir/secret.key`（自动 chmod 0600），都不存在则生成新密钥；若库中已有密文但无密钥则**拒绝启动**（`db/secrets.go:349-414`）；启动时 `checkSecretKey` 逐列尝试解密所有已封值以失败即停（`secrets.go:322`）；`backfillSecrets` 幂等加密历史明文（`secrets.go:419`）；`RotateSecretKey` 在单事务内原子重加密并可 bump 密码版本（`secrets.go:479`）。加密列覆盖（`secrets.go:79-102`）：`llm_profiles.api_key/proxy/custom_headers`、`mcp_servers.env`、`task_credentials.password`、`notification_channels.config`、`chat_bridges.config`、`tools.exec`（仅 `system=false`）、`traffic_evidence_snapshots.req_head/resp_head`、`traffic_rewrite_rules.matchers/actions`、`traffic_tamper_hooks.source/matchers` 及版本表、`proxy_pool` 地址、以及 settings 键 `dnslog_config`、`brave_search_api_key`、`tavily_search_api_key`、`keenable_search_api_key`、`web_search_proxy`、`global_proxy`、`proxy_check_url`。**`task_credentials` 除 password 外（domain/username/note）明文；traffic 快照的 url/method/status 等元数据明文。**
- **schema 层校验不完整处**：`findings.status/severity/verification_status/report_state`、`notification_*` 状态、`target_pins.status` 均**无 CHECK**，由 server 白名单校验（`schema.sql:1304-1308,1366-1369`）；改动这些边界按 AGENTS.md 必须所有者批准。

## 6. CTF 视角

- **直接有用（保留）**：`explorations`/`exploration_nodes`/`exploration_edges`/`exploration_anchors`（推理轨迹，CTF 解题历史的核心）；`assets`（目标/服务清点）；`findings` + `traffic_evidence_snapshots` + `finding_traffic_bindings`（带真实请求响应的证据链）；`activity`（工具调用与 token 账本）；`intercept_pending`/`target_pins`/`task_scope_egress`/`task_path_scope`（安全边界，不可放宽）；`users`/`user_sessions` 认证；`settings`/`llm_profiles`/`mcp_servers`/`tools`/`agents` 运行必需。
- **企业资产测绘/合规属性较强，可评估精简**：`companies`/`company_scope`（含 ICP、keyword、企业归因）、`asset_dsl.go`（企业资产检索 DSL）、`finding_assets.go` 的"按资产全局 finding 树"、`task_asset_links` 的企业来源审计。注意这些与 `task_scope_egress` 的 operator 批准链路耦合，精简需先评估其对 egress 冻结的影响（属安全边界改动，须所有者批准）。
- **研究性/运营性，CTF 低频**：`lessons.go`/rsi 三表（证据门控经验库，影子模式）、`jepa*.go`/dreamer 表（世界模型/后台反思）、`coverage_ledger`/`coverage_frontier`/`coverage_epochs` 与 `puct*.go`/`tournament.go`（主动 SLAM 覆盖度与搜索排序）、`notification_*`/`chat_bridge*`/`chat_mentions`（IM 通知与接入）、`clean_room.go`、`android_frontier.go`、`proxy_pool.go`、`cors_verification.go`。这些多为独立表组，删减需要新迁移而非改 `schema.sql` 已有定义（已发布迁移的 checksum 受校验，不能改旧迁移）。
- **与 `docs/PLAN-ctf-focus.md` 的关系**：P3 是**目录移动**（`jepa/`、`android/`、`extension/`、`chatbridge/`、`notify/` 等），不改 db 表；但搬走的功能其表/仓储会变成死代码，可作为后续瘦身候选。P4 明确**保留归档**（`task_archives`/`task_archives_restore.go` 属归档数据面，与 `archivestore/` 配套，不可当死代码删）。红线要求 scope/target gate/egress/intercept/认证/密钥的改动必须先获所有者批准——这些边界恰好在 db 的 `task_scope_egress`、`target_pins`、`intercept_pending`、`task_path_scope`、`secrets.go`、`users.go` 中落库与实施。

## 7. 疑问与值得深入的点

1. **锚点的完整性与成本**：`exploration_anchors` 没有 `exploration_id`，跨任务隔离完全依赖 `node_id` 的所属探索图；`task_archives_restore.go:125` 需要锁 `assets, exploration_anchors` 做重映射。大规模锚点（GIN/索引仅 `anchor_asset`）下的查询与删除路径值得审视。
2. **schema.sql 每次启动都执行**：除了 `CREATE TABLE IF NOT EXISTS`，还含 ALTER、回填 INSERT（如 `task_asset_links`、users 种子、mcp ScopeSentry）和强断言 DO 块（`schema.sql:254-270`）。启动成本与并发实例间的 advisory lock 竞争值得关注；`docs/ARCHITECTURE.md` 的索引恢复断言是否适合 CTF 轻部署。
3. **迁移编号边界与无 down**：`lastNumberedMigration=49` 后文件名即身份、`depends-on` 头注释；`migrations/` 有两个 `0050_*` 文件与若干无编号文件，靠 `fs.ReadDir` 顺序+依赖解析编号；没有 down/回滚文件，仅前向迁移。需确认 `named_migrations_test.go` 覆盖了哪些不变量。
4. **认证现状的注释冲突**：`0029_users.sql` 头注释说"Nothing reads these tables yet"，但 `db/users.go` 头注释说登录已读 `users` 行并写入 `user_sessions`（`server/auth.go`）。需核对 `server/auth.go` 实际路径，判断旧注释是否已过期。
5. **`task_scope` vs `task_scope_egress` 的语义落差**：注释明确 `task_scope` 不是强制边界，真正约束是 `task_scope_egress`（仅 operator 批准的 company grant 物化）。需确认 CTF 场景下用户手动添加的单个 target scope 是否真的会进入 egress 拦截，还是只影响覆盖度统计。
6. **Turbo 自动批准的可审计边界**：`tasks.turbo` 使审批记录以 `decided_by='turbo'` 自动通过（`db/turbo.go`）；这是对审批链的自动化路径，需确认其适用范围（哪些请求"one only an operator decides"被排除）与审计留存。
7. **证据快照只存 head/hash/长度**：`traffic_evidence_snapshots` 不存 body，只存 `req_hash/resp_hash` 与截断的 head（且 head 加密）。需与 `evidence/` 包及 `traffic/` 存储核对 body 的留存位置和回放能力，避免误判证据链完整性。
8. **`db/config.go` 命名与职责混杂**：同时承载 `llm_profiles` 与 `agents`/prompt/变量目录等多组仓储（1185 行），文件边界与表分组不完全对应，后续瘦身/迁移时导航成本高。

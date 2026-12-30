# ARTEX 0.4.8 源码全景解读

> 调研对象：`upstream/ARTEX-0.4.8-源码与武器知识库-20261211/`（只读上游）
> 路径约定：文中 `source/…`、`runtime/…` 指上游包内对应目录；可编辑工作副本在 `src/artex/`
> 目的：为「把 ARTEX 改造成 CTF 专用 Agent」做前置摸底
> 调研日期：2026-12-30

---

## 0. 一页速览

| 维度 | 结论 |
| --- | --- |
| 项目本质 | **ARTEX**：AI 自主渗透测试系统，Go 单体后端（内嵌 Next.js 前端）+ PostgreSQL |
| 源码基线 | `ARTEX-private 0.4.3` 权威源码 + 0.4.8 二进制增量（401 个新函数 / 18 个包）还原；`source/VERSION = 0.4.3` |
| 代码规模 | **808 个 .go 文件 / 约 20.1 万行**（不含 `_reverse` 证据） |
| 核心架构 | **双图**（全局资产图 + 每任务探索图）+ **多 Agent 编排**（goals → planner → worker×N → mainagent）+ 事件驱动 Engine |
| Agent SDK | `github.com/Autumn-27/norma v0.4.3`（agentcore / tool / skill / permission / hook / transcript / compaction） |
| 工具面 | 代码内约 **84 个具名工具**（32 领域 + 54 server 侧）+ SDK 通用工具（Bash/Read/Write/Edit/Glob/Grep/…）+ MCP/技能动态工具 + 0.4.8 工具目录种子 **50 条** |
| 知识资产 | 65 个技能、**9580** 条 POC（knowledge.db FTS5 + 9232 个 pocs 目录）、**213274** 条 CVE、302MB tgsec KB、14035 个 nuclei YAML、25 个工具包（569MB） |
| 数据层 | PostgreSQL **67 张表**（`db/schema.sql` 启动时幂等建表）+ 两个 SQLite 知识库 |
| 授权 | 0.4.8 **重新引入 license gate**（`server/license.go`；Ed25519 + 机器/MAC 绑定；`releaseBypass` 测试旁路） |
| 本机环境现状 | **Go 未安装**（apt 候选 1.27）；Node v24.24.0 / pnpm 12.26.0；PostgreSQL 18.7；Python 3.14.10；外网可达 |
| 能否直接跑 | **不能**：`runtime/` 缺 `artex` 二进制与 `config.example.json`（说明文档与实际包不一致），源码需先装 Go 才能构建 |
| 是否 git 仓库 | 上游包本身非 git；工作区根目录已初始化 git（尚无提交基线）。`_tooling/build_recon_043.py` 内路径写死为 `/home/xiaoliu/...`，本机不存在 |

---

## 1. 包结构与来源

```
upstream/ARTEX-0.4.8-源码与武器知识库-20261211/   # 只读；工作副本在 src/artex/
├── 完整包说明.md                 # 包说明（部分描述与实物不符，见 §12）
├── source/                       # 0.4.8 还原源码（Go 工程根 = source/go.mod）
│   ├── agent/ db/ server/ ...    # 主要 Go 包
│   ├── cmd/artex/                # 主入口
│   ├── web/                      # Next.js 前端源码
│   ├── webui/dist/               # 0.4.8 前端构建产物（embedui 用）
│   ├── server/webui/dist/        # 同上（实际 embed 路径）
│   ├── _reverse/                 # 0.4.8 二进制还原证据（投影/结构/decomp/asm/delta）
│   └── _tooling/                 # 生成器、overlay_043（可编辑源子集）、E2E/差分脚本
└── runtime/                      # 发布包运行时资产（约 1.7GB）
    ├── data/tools/               # 25 个随包工具（569MB）
    ├── data/deploy-defaults.json # 部署者默认配置（来自 Windows 开发机）
    ├── redteam/                  # knowledge.db / cve.db / pocs / kb-tgsec
    ├── skills/                   # 65 个技能
    ├── nuclei-templates/         # 14035 个 YAML
    ├── defaults.sql              # 部署者默认 prompt/设置（首启应用一次）
    └── *.sh / requirements.txt   # 启动与安装脚本
```

### 1.1 源码是怎么来的（重要认知）

- 不是纯反编译：主工程 = **0.4.3 真源码** + **0.4.8 增量函数**（`_reverse/delta_real_new_043_048.json`，401 条，分布：server 173、db 65、agent 60、notify 44、traffic 20、licensing 12 等）。
- `_reverse/`：`0.4.8-source-projection.txt`（5504 行，包→文件→函数→原行号）、`0.4.8-structs.txt`、`decomp/`（1097 个 Ghidra 伪 C）、`asm/`（21 个包目录）。
- `_tooling/overlay_043/` 是「可编辑源」的副本子集；`_tooling/build_recon_043.py` 会把这个 overlay 覆盖到生成树。**本机无法运行生成器**（路径写死）；也不要运行它。改动只在工作副本 `src/artex/` 进行（ADR 0001）。
- `_tooling/e2e/`：`mock_llm.py`（假 LLM 相位驱动）、`run_e2e.py`（假 LLM 全链路）、`diff_v2.py` / `diff_api.py`（原版差分）。**原版二进制不在包内**，差分脚本无法直接跑。
- `_tooling/patched/` 为空（原版旁路补丁未随包）。

---

## 2. 技术栈

`source/go.mod`：`module github.com/Autumn-27/artex`，`go 1.26.10`。

| 依赖 | 用途 |
| --- | --- |
| `github.com/Autumn-27/norma v0.4.3` | Agent 运行时 SDK（agentcore/tool/skill/permission/hook/transcript/compaction） |
| `github.com/jackc/pgx/v5` | PostgreSQL 驱动 |
| `github.com/lqqyt2423/go-mitmproxy` | 流量录制 MITM 代理 |
| `modernc.org/sqlite` | 纯 Go SQLite（knowledge.db / cve.db / traffic 索引） |
| `github.com/miekg/dns`、`projectdiscovery/dnsx` | DNS 解析/补全 |
| `github.com/golang-jwt/jwt/v5` | 登录态 |
| `golang.org/x/crypto` | 凭据加密（AES-GCM）、授权签名等 |
| `logrus`、`gopsutil`、`go-mitmproxy`、`klauspost/compress` | 日志/系统指标/代理/压缩 |

前端：Next.js `^16.2.9`、React 19、shadcn/radix、AntV G6 / React Flow（图谱）、TanStack Table、recharts。构建为 **静态导出**（`npm run build:static`），通过 `go:embed`（`-tags embedui`）打进二进制。

---

## 3. 运行形态与启动顺序

### 3.1 启动流程（`cmd/artex/main.go`）

1. 解析 flag：`-addr 127.0.0.1:8787`、`-data <exe>/data`、`-proxy 127.0.0.1:8788`；`artex doctor` 先分支做部署预检。
2. **单实例锁**（首次打开存储前）：同一 DB / 同一 data 目录只允许一个进程。
3. `server.StartLogCapture()`（内存日志环，页面 `/logs` 用）。
4. `selfupdate.Bootstrap()`（暂存新版换装 / 失败回滚；退出码 75 让守护脚本重启）。
5. `server.NewManager(dataDir, proxyAddr)`：DB、各 store、工具/Agent 种子、Engine、插件、通知、清理。
6. `server.New(ctx, mgr, skillDir, dataDir, configBaseDir)`：注册路由、启动后台（scheduler/notifier/proxy watchdog 等）。
7. `restrictSensitiveFile(config.json / jwt.key)`（chmod 0600）。
8. `server.NewGate(...)` 反测绘伪装门（绑非 loopback 默认开启）。
9. `kb.Open(kbDir)` → `SetKnowledge`；`agent.OpenCVE(kbDir)`。
10. 起 HTTP（默认 IPv4 回环 + 补 [::1] 双栈）；等待信号或更新重启。

> 注：`cmd/artex/license_gate.go` 的注释写「0.3.63 起授权已移除」，但 0.4.8 的分支在 `server/license.go` **重新引入**了 license gate（`server/server.go:1260` 的中间件链）。以代码实际为准。

### 3.2 HTTP 路由与中间件

`server/server.go` 的 `Handler()`：

```
root mux
 ├─ /api/  → cors( requireAuth( requireLicense(mux) ) )
 ├─ GET /s/{token}/{name}  → 暂存下载（免 auth/license）
 └─ /     → 内嵌 webui 静态（SPA）
外层再包 gate.wrap(root)（伪装门控，/s/ 豁免）
```

- `server/server.go` 内约 **390 个** `mux.HandleFunc` 路由（`GET/POST/PATCH/DELETE` 方法路由）。
- 认证：JWT（`/api/auth/login|init|refresh|logout`）、游客只读、SSE 一次性 ticket（`POST /api/sse-ticket`）。
- 静态前端不鉴权，数据全在 API 上。

### 3.3 前端

- 源码 `web/`：190 个 `.tsx` / 44 个 `.ts`，App Router 路由：`(auth)/login|setup`、`(main)/dashboard|chat|function|system|help|webshell|c2|intranet|proxy-pool|armor`。
- 构建产物同时存在于 `webui/dist` 与 `server/webui/dist`（约 312 文件）；`-tags embedui` 时嵌入。要改 UI 必须重跑 `npm run build:static` 并拷贝到 `server/webui/dist`。

---

## 4. 核心领域模型：双图 + 任务

### 4.1 资产图（全局共享，`assets` 表，34 列）

- 类型：`root_domain / subdomain / ip / app / service / endpoint`。
- 字段含 domain/root_domain/ip/port/url/service_type/technologies/status_code/auth/params/extra 等；**去重 key、父子关系由程序计算，agent 只提交原始信息**。
- 归属 `company`；任务通过 `task_asset_links`、`task_scope` 关联。

### 4.2 探索图（每任务独立，`exploration_nodes/edges/anchors`）

- 节点 `kind`：`goal / intent / fact / finding / hint`，带 payload JSON、priority、state、origin、owner、blocked_reason 等。
- 边 `rel`：`spawns / derived_from / yields / proves` 等，构成血缘链。
- `exploration_anchors(node_id, asset_id)` 把意图/事实/漏洞锚到资产，支撑覆盖度与资产反查。
- `tasks` 表字段：id/name/description/goal/exploration_id/status/paused/queued/queue_mode/llm_profile_id/company_id/parent_ref/timeout_seconds/plan_heartbeat_seconds/coverage_enabled/deadline_at/…。

### 4.3 覆盖度

`task_scope` 是「授权边界 + 覆盖度分母」；`list_untested_assets`、`add_task_scope` 等工具围绕它工作（`coverage_enabled` 可关）。

---

## 5. 任务全链路（编排主流程）

```
POST /api/tasks (createTaskReq: description/goal/name/worker_count/seed_first_intent/...)
  → Manager.CreateTaskWithOptions  (requireLicense)
  → launchTask → seed() → (seedFirstIntent) → admitTask/startTaskEngine
  → createGoals: LLM DecomposeGoals → set_constraints / add_task_scope / set_goals
  → engine.Run: planner 循环 + N 个 worker
        planner(Plan) → add_intent → frontier
        worker 领取 intent → Bash/Read/Write/工具 → record_fact / insert_assets / report_finding
        → find edge/derived → planner 再唤醒 → prove_goal → 任务 done
  → 报告 / 归档 / 通知
```

- **planner 是唯一意图生成者**：`add_intent`（支持批量 intents 数组、asset_ids、parent_ids、priority、chain_tags）。
- **worker 只执行一条意图**：完成即 `record_fact` / `report_finding` 后停止。
- **prove_goal**：把证据节点连到目标并标 met；证据必须是 confirmed finding / fact。
- **goal_met**：一次性宣布整个任务完成（默认不绑定任何 agent，`defaultUnbound`）。
- **Engine**（`server/engine.go`，1541 行）：每任务 runtime（planner + N worker goroutine）、FIFO 准入、暂停/恢复、steer（不打断注入纠偏）、kill_work、deadline/超时、压缩（compaction / cold-digest / noa）、活动事件与 SSE 广播。
- **失败/中断恢复**：`restoreTaskRuntimes` 重启时把 running intent 打回 open 等（见 main.go 单实例锁注释）。

---

## 6. Agent 体系

### 6.1 内置角色（`db/db.go` builtinAgents + 部署配置）

| key | 名称 | 职责 | 提示词可编辑 |
| --- | --- | --- | --- |
| `goals` | 目标拆解 | 从目标/描述抽取最终目标 + 操作约束 + 资产范围 | 是 |
| `planner` | 规划 | 读态势、判目标、只产意图 | 是 |
| `worker` | 执行 | 领一条意图、执行、写回 | 是 |
| `worker.intranet` | 执行·内网 | 有立足点/隧道时的 worker 提示词变体 | 是 |
| `mainagent` | 主 | 人机接口：hint/意图/steer/kill/目标 | 是 |
| `auto` | Auto | 用工具操作平台（任务/技能/自定义工具/MCP） | 是 |
| `pentest` | 渗透测试 | 独立渗透 agent，一人走完整链（对话页驱动） | 是 |
| 专家 | `exploit` / `cloud` / `avevasion` / `verifier` / `retester` / `kb_curator` | 专项执行/验证/复测/知识治理 | 是 |

> 专家 agent 由 `server/orchestration.go` 等创建和触发（`agent_prompts` 里也有种子）。`seedOperationalToolBindings` 给 worker/exploit/cloud/avevasion/mainagent/pentest 补绑会话、隧道、马生成、凭据工具。

### 6.2 提示词机制（改 Prompt 的核心知识）

- 默认提示词是 **Go 字符串常量**（`agent/worker.go`、`planner.go`、`goals.go`、`promptcatalog.go` 等）→ 启动时 seed 进 `agent_prompts` 表；**DB 中的版本优先**（`PromptOverride`，见 `agent/prompt.go`）。
- 提示词是 **Go template**（`{{.Goal}}` 等，变量目录在 `agent_prompt_vars`；`{{.Now}}` 全局）。渲染失败回退默认。
- **代码固定尾段不可编辑**（DB 改不掉）：
  - 流量工具说明 `workerTrafficBlock`
  - 中间产物输出规约 `artifactSpec / workerArtifactSpec`
  - `untrustedDataRule`、证据先行、工具纪律、meta 铁律（`chainskel.PlannerMetaRules / WorkerMetaRules`）
  - 内网期 red line（`workerIntranetRules`）
  - 落马优先（`workerShellOpportunityRule`）、会话登记铁律（`workerSessionLedgerRule`）
  - 破甲段 `armorBlock`（放在最末，recency 最高）
- `runtime/defaults.sql` 与 `data/deploy-defaults.json` 会在首启时把 **部署者版本**的 prompt 覆盖进库（只在当前是 version=1 种子时），所以改完代码种子后还要处理这两个文件，否则被覆盖。

### 6.3 破甲（armor）+ 拒答守卫

- `agent/armor.go`：运营方文本通过 `ArmorResolver` 追加到系统提示末尾；只注入 worker/chat/mainagent（planner/goals 不注入）；带 role-token 清洗。
- `goaltext/normalize.go`：约 389 行的词表改写（把易触发拒答的字面改成中性描述），用在任务目标等文本上。
- `agent/refusal_guard.go`：拒答检测 + 最多 5 轮重试 + 兜底 Provider；计数器 `detected/rescued/gave_up/fallback_hit/fallback_saved`，`/api/armor/status` 读取。
- 部署默认：`armor_enabled=false`（预设 4 套在 `deploy-defaults.json` 里，但默认未开）。

### 6.4 反问决策链（chainskel）

- `agent/chainskel/`：9 类骨架 `web / ad / app / priv / pwn / recon / rev / pivot / meta`（各 15~19 行 `.md`，`go:embed`）。
- 注入方式：意图的 `chain_tags`（≤2 个，非法值报错）或回退关键词匹配（`keywordRules`）→ worker system 追加 `<chains-skeleton>` 区块（总上限 8000 runes）。
- L4 指引：`RefsGuideForIntent` 给出 `skills/chains-<类别>/refs/` 原文路径。
- **CTF 相关**：`pwn`、`rev`、`web` 骨架已存在；缺 `crypto / misc / forensics / osint`。

---

## 7. 工具系统

### 7.1 分层

| 层 | 内容 | 来源 |
| --- | --- | --- |
| SDK 通用 | Bash、Read、Write、Edit、MultiEdit、LS、Glob、Grep、TodoWrite、WebFetch、web_search、sleep 等 | `actool.DefaultTools()` |
| 交互式 shell | `shell_open / shell_send / shell_close` 等（agent.interactive_shell 开时注入） | norma |
| 领域工具 | 32 个（探索图/资产/知识库里） | `agent/tools.go`、`tools_insert.go`、`kbtools.go`、`cvetools.go` |
| 运营工具 | ~54 个（会话/webshell/隧道/流量/C2/凭据/VPS/平台管理/子任务） | `server/session.go`、`tunnel.go`、`c2_server.go`、`vps.go`、`subagents.go`、`orchestration.go`、`platform_tools.go`、`traffic/` |
| 0.4.8 工具目录 | 50 条 desc/schema/agents 快照（种子数据，行为 handler 仍在代码） | `db/tools_seed_048.go` |
| 动态 | MCP：`mcp__<server>__<tool>`（deferred/按技能解锁）；技能：`Skill` 元工具；自定义工具（command/script/http） | `server/assembly.go`、`agent/toolcatalog.go` |

**32 个领域工具**：`add_company_scope add_hint add_intent add_task_scope cancel_intent confirm_fact cve_search expand_digest get_worker_output get_worker_trace goal_met graph_overview insert_assets kb_add kb_get kb_search kill_work list_assets list_companies list_facts list_findings list_goals list_untested_assets list_worker_traces node_detail prove_goal record_fact report_finding search_all_worker_traces set_constraints set_goals steer_work`

**0.4.8 目录 50 条**：`add_credential add_intent add_task_scope bind_finding_traffic c2_exec c2_list_sessions c2_task_result confirm_fact credential_reuse_plan cve_search generate_webshell get_finding_check_context get_task_graph get_task_node_detail get_task_worker_trace insert_assets kb_add kb_get kb_search kill_work list_assets list_credentials list_facts list_findings list_sessions list_task_findings list_task_worker_traces node_detail prove_goal record_fact record_finding_check_result register_session report_finding reverse_listen search_task_worker_traces session_eval session_exec session_read session_recon session_write stage_share traffic_blob traffic_get traffic_search tunnel_deploy tunnel_list tunnel_probe tunnel_teardown update_finding_report vps_exec`

**server 侧 54 个**（除上表重叠外的主要工具）：`register_session session_exec session_eval session_read session_write session_recon list_sessions generate_webshell reverse_listen tunnel_probe tunnel_deploy tunnel_list tunnel_teardown add_credential list_credentials credential_reuse_plan traffic_search traffic_get traffic_blob c2_exec c2_list_sessions c2_task_result stage_share vps_exec spawn_task pause_task add_task_hint list_tasks list_task_findings get_task_graph get_task_node_detail get_task_worker_trace list_task_worker_traces search_task_worker_traces get_task_graph bind_finding_traffic get_finding_traffic get_finding_check_context record_finding_check_result get_finding_retest_context record_finding_retest_result update_finding_report list_llm_profiles create_skill update_skill_file create_custom_tool update_custom_tool create_mcp update_mcp delete_assets_by_host run_nuclei fofa proxy_pool_control` 等。

### 7.2 工具表语义（`db/tools` + `ToolResolve`）

- 表列：`key, system, description, schema, agents(jsonb), enabled, kind, exec, deferred`。
- `BuiltinToolSeeds()` 把内置工具写入表（首次插入 `ON CONFLICT DO NOTHING`，**不覆盖用户编辑**）；`ToolResolve` 运行时按 agent 绑定过滤：
  - 未绑定的内置工具 → 从该 agent 丢弃；
  - 描述/schema 以 DB 覆盖；schema 里带 `default` 的标量参数在缺失时注入默认值；
  - `kind=shell` 的行不执行，只把「已安装的命令行工具」追加到 Bash 描述；
  - MCP/技能/host 工具无行，原样通过。
- Agent 可用 `create_custom_tool`（command/script/http）、`create_skill/update_skill_file`、`create_mcp/update_mcp` 动态扩展工具面。

### 7.3 执行安全闸（Guard / Intercept）

- `agentcore.Options.PermissionMode = permission.ModeBypass`，真正把关的是 **hook**：
  - `guard/guard.go` PreToolUse：出口审查（出站含 LLM key/jwt.key/PG 密码等指纹 → deny）、RoE（按 `task_scope` 校验 Bash/HTTP 目标，默认 `roe_enforcement=warn`）、tarpit 熔断、DB 拦截规则。
  - `intercept`：DB 规则 allow/deny/**ask**（ask 生成 pending 等人工在 `/api/intercept/pending/{id}/decide` 决定）；支持 LLM judge（`llm_judge_*" 设置）。
  - 默认内置规则：`rm -rf`、删系统目录、mkfs、dd 写盘、fork 炸弹、关机、kill -9 -1、iptables flush、SQL DROP/TRUNCATE、Mongo drop、Redis FLUSHALL、HTTP DELETE、批量 clear/wipe 路径、数据外泄管道等（全部可在 DB 关/删）。
- `guard/egress.go`、`guard/roe.go`、`guard/ban.go`、`guard/tarpit.go` 为实作文件。

---

## 8. 知识与技能资产

### 8.1 技能（`runtime/skills`，65 个）

- 目录式：`<name>/SKILL.md`，YAML front matter：`name / description / whenToUse / role / enabled / mcps`，正文是方法论与命令；
  - `role` 取值如 `recon / exploit / internal / vuln-scan / plan`；
  - `mcps` 声明该技能依赖的 MCP server（可见技能 → 该 MCP 工具 deferred + 解锁式加载）。
- 加载：`norma/skill.LoadDir(skillDir)`；按 `agent_skill_visibility` 给每个 agent 组装 `Skill` 元工具（`server/assembly.go wireAgentAugment`）。
- 默认可见性表在 `db/db.go builtinSkillVisibility`（recon/exploit/internal/chains 等分给 worker/pentest/exploit/cloud/planner；`playwright-cli`、`scopesentry` 等默认不可见）。
- **技能预查**（`agent/skills_preflight.go`）：按意图/目标关键词匹配「可见技能」，把名称+描述+「用 Skill() 载入」推给 worker（不注入正文，保留计量/解锁/compaction 机制）。
- 分类目录 `skills/_domains/<域>/...` 是嵌套资料（如 reverse-engineering/rev-skills-pack），不被 LoadDir 直接当技能。
- 仓库里的 65 个技能以渗透/红队为主：recon（active-scan/recon-pipeline/fofa/hunter/quake/shodan/…）、exploit（credential-attack/unauth-exploit/webshell-toolkit/…）、internal（chisel-tunnel/frp-tunnel/suo5-tunnel/gogo-scan/…）、chains-*（9 类）、kbc-*（第三方知识库）、tgsec-* 等。

### 8.2 知识库

| 资产 | 内容 | 规模 |
| --- | --- | --- |
| `redteam/knowledge.db` | `poc` 表 + `poc_fts` FTS5 | 9580 条 |
| `redteam/pocs/` | 每条一个目录，内含 `poc.txt`（实测/结论/载荷/判据） | 9232 个目录 |
| `redteam/cve.db` | `cve` 表 + `cve_fts` | 213274 条（2022–2026） |
| `redteam/kb-tgsec/` | TGSEC 知识库（md/路由/案例） | 302MB |
| `nuclei-templates/` | nuclei 模板 | 14035 个 YAML |

- `kb` 包（`kb/kb.go`）：只写 DSH 已定义列，`poc` 的 category 枚举（rce/deserialization/file-upload/sqli/unauthorized/auth-bypass/weak-password/ssrf/xxe/path-traversal/info-leak/privesc/tunnel + methodology/recon/frontend-reverse/app-audit/env/waf/protocol/other），自动分类/极性（negative 标记）；`kb_search/kb_get/kb_add` 工具；启动时 `KBPreflightBlock` 自动预查注入。
- `cve_search` 工具查 cve.db，`kb_search` 查 poc.db —— 分工：查「有什么洞」vs 查「怎么打」。

### 8.3 随包工具（`runtime/data/tools`，25 个）

`chisel dirsearch dnsx ffuf frpc frps fscan gogo gospider httpx katana ksubdomain ligolo-agent ligolo-proxy mcp mihomo naabu nuclei oneforall peass penelope.py subfinder suo5 suo5-payloads wordlists`。
- `server/autobind.go` 会扫描工具目录并自动登记为 `shell` 类型工具（让模型知道本机有哪些 CLI）。
- 另有 `data/tools/python313/`（若存在）会被加入 PATH（`start-artex.sh`）。

---

## 9. 数据层（PostgreSQL 67 表）

按域分组（`db/schema.sql`）：

- **资产/组织**：companies, assets, company_scope, task_asset_links
- **任务**：tasks, task_categories, task_templates, task_relations, task_relations, task_scope, pending_scope, task_constraints, task_llm_profiles
- **探索图**：explorations, exploration_nodes, exploration_edges, exploration_anchors, activity, main_sessions
- **漏洞**：findings, finding_surface_overrides, finding_retests, finding_checks, finding_traffic_bindings, traffic_evidence_snapshots
- **Agent**：agents, agent_prompts, agent_prompt_vars, agent_visibility, agent_skill_visibility, agent_triggers, tool_usage, skill_usage, skill_categories, skill_docs
- **工具/扩展**：tools, custom tools（在 tools 表）, mcp_servers, mcp_tools_cache
- **会话/内网**：sessions, webshell_commands, credentials, tunnels, vps_hosts
- **C2**：c2_listeners, c2_sessions, c2_tasks, c2_events, c2_files
- **代理/流量**：egress_proxies；traffic 用 SQLite 本地索引
- **配置/运维**：settings, llm_profiles, llm_profile_health, intercept_rules, intercept_pending, asset_intercept_rules, task_intercept_rules, notification_channels/events/deliveries, scheduler_state, server_logs, conversations, conversation_activities, side_question_sessions/requests, kb_entry_meta, armor_presets, task_archives

> `db/schema.sql` 启动时幂等执行；代码里还有若干 `ALTER TABLE ... ADD COLUMN` 的 0.4.8 增量（如 tasks 三列）。

---

## 10. 授权与安全机制（改造必看）

### 10.1 License（`server/license.go` + `licensing/`）

- `releaseBypass` 变量（默认 `"0"`）：为 `"1"` 时 `LicenseState` 直接返回本地测试/永久，`requireLicense` 放行（编译期 `-ldflags -X github.com/Autumn-27/artex/server.releaseBypass=1` 或改源码）。
- 正式校验：读 `settings` 的 `license.code` → `licensing.Verify`（Ed25519 签名，格式 `ARTEX-<base32>.<base64url>`）→ 机器码/MACID 绑定；另有 `DebuggerPresent / IntegrityViolated / HostileToolPresent / AnomalyTripped` 反调试反作弊检查。
- `licenseExempt`：`/api/auth/`、`/api/license/`、`/api/health`、`/api/version`、`/api/guest/`、`/api/update/`、`/api/setup/`。
- 注意：`db.guardTestDsn` 的 `_test` 库名限制 **只在 `go test` 二进制**（`testing.Testing()`）生效，与 `releaseBypass` 无关；交接文档写的「测试构建强制 _test 库」在当前代码里不成立。

### 10.2 反测绘 Gate（`server/gate.go`）

- 非 loopback 监听时默认开启：随机路径（`data/gate.path` 或 `ARTEX_GATE_PATH`）、HMAC cookie（`artex_gate=exp.hmac`）、未通过返回假 nginx 页；`/s/` 豁免。
- 环境变量：`ARTEX_GATE=0/off` 关；`ARTEX_GATE_TOKEN` 访问密码；`ARTEX_GATE_TTL_HOURS` 默认 168。

### 10.3 其他

- 单实例锁（`instanceKey` = 库 DSN 或 data 目录）。
- selfupdate 包保留，但页面「一键更新」路由已在 0.3.16 注释掉（不再自动更新）。
- 出口审查 / RoE / 拦截规则 / tarpit / 代理池封禁切换（见 §7.3）。
- 敏感文件权限收紧（config.json / jwt.key）。

---

## 11. 构建与运行现状（本机）

### 11.1 缺失与现状

| 项 | 状态 |
| --- | --- |
| Go 工具链 | **未安装**（`which go` 无；apt 候选 `golang-go 2:1.27~1`） |
| 模块缓存 | `$HOME/go` 不存在，需联网拉依赖（proxy.golang.org 可达） |
| Node/pnpm | v24.24.0 / pnpm 12.26.0（前端可构建） |
| PostgreSQL | 18.7 客户端已装（服务端需确认已在跑） |
| `runtime/artex` | **不存在**（包内无二进制） |
| `runtime/config.example.json` | **不存在**（README-linux.txt 提到，但包内没有） |
| `runtime/data` | 存在但只有空目录 + tools + deploy-defaults.json；无 jwt.key |
| git | 无仓库 |

### 11.2 构建命令（来自 `完整包说明.md`）

```bash
# 安装 Go 1.27 后
cd source
GOTOOLCHAIN=go1.27.0 GOFLAGS=-mod=mod go build -tags embedui -o artex ./cmd/artex
# 前端（可选，已带 dist）
cd web && npm ci && npm run build:static && cp -r out ../server/webui/dist
```

### 11.3 组装运行（需先建库、写 config.json）

```bash
mkdir -p /tmp/artex-run && cd /tmp/artex-run
ln -sfn "$PKG/runtime/data" data
ln -sfn "$PKG/runtime/redteam" redteam
ln -sfn "$PKG/runtime/skills" skills
ln -sfn "$PKG/runtime/nuclei-templates" nuclei-templates
cp artex .
# config.json: database{host,port,user,password,dbname,sslmode}（或 ARTEX_PG_DSN）
ARTEX_PG_DSN='postgres://user:pass@127.0.0.1:5432/artex?sslmode=disable' \
ARTEX_HOME=$PWD ARTEX_KB_DIR=$PWD/redteam ./artex
# 打开 http://127.0.0.1:8787 → /setup 设管理员密码
```

> 注意：`runtime/defaults.sql` 的 prompt 是 **Windows 开发机**版本（worker 段写死了「你的命令执行在 Windows 上、shell 是 PowerShell/cmd」），在 Linux 上跑会被首启应用。做 CTF 改造时应重写或删除这份 defaults。

---

## 12. 说明文档与实物的偏差（避坑）

1. `完整包说明.md` 的目录树写 `source/ARTEX-0.4.8-逆源码-v2/`、`runtime/config.example.json`，实物是 `source/` 直接作为工程根、且没有 config.example.json。
2. `runtime/README-linux.txt` 说包内带 `artex` 二进制、`toolkit/`、冰蝎哥斯拉 jar —— 实物没有 `artex`，工具在 `data/tools`，`redteam/` 下无 `toolkit/`。
3. 交接文档说「releaseBypass 测试构建强制 `_test` 库」—— 代码里该限制只对 `go test`。
4. `source/VERSION` 是 `0.4.3`（基线版本号），而工程目标是 0.4.8 行为。
5. `cmd/artex/license_gate.go` 注释说授权已移除，但 `server/license.go` 与 `Handler()` 中间件链在 0.4.8 又加了回来。

---

## 13. 面向 CTF 的改造点（重点）

### 13.1 CTF 与渗透平台的根本差异

| 维度 | ARTEX 现状 | CTF 需要 |
| --- | --- | --- |
| 目标 | 网络资产（域名/IP/站点），强调 scope/RoE | 题目（附件/源码/靶场 URL/远程服务），无授权 scope |
| 产物 | finding（漏洞）+ 报告 | **flag**（可校验字符串），一个题一个 flag |
| 分类 | web/ad/app/priv/pwn/recon/rev/pivot/meta | **web/pwn/rev/crypto/misc/forensics/osint** 等题类路由 |
| 执行 | Bash + 主动扫描工具、内网横向 | 本地文件分析、脚本、调试器、靶场交互；不需内网隧道 |
| 节奏 | 多 worker 长周期探索 | 单题短周期、步数/时间预算敏感，一题一解即可收尾 |
| 安全闸 | RoE、拦截规则、审批 ask | 会误伤（DELETE、curl 等），应关闭或放宽 |

### 13.2 可直接复用

- **编排骨架**：goals → planner → worker → prove_goal 的双图循环天然适合「一道题 = 一个任务」。
- **工具执行面**：Bash/Read/Write/Glob/Grep + 交互式 shell + 工作目录产物规约。
- **知识化**：SKILL.md 技能 + 预查；knowledge.db/POC 库（可补充 CTF 题解库）。
- **决策链**：`chainskel` 的 `web/pwn/rev` 骨架可直接用，`meta` 卡住纪律通用。
- **破甲/拒答守卫**：LLM 对 CTF 攻击类请求也会拒答，现成机制可保留。
- **可观测/前端**：任务/活动/会话/工作区已有 UI，可加 CTF 字段与视图。
- **`seed_first_intent`**：建任务时直接下发一条种子意图，CTF 单 work 可省掉首轮 planner（代码注释已提到 CTF 场景）。

### 13.3 必改与建议

#### A. 去授权、能启动（最先做）
- `server/license.go`：`releaseBypass` 默认改 `"1"`，或构建时 `-ldflags`；也可直接删除 `requireLicense` 中间件（`server/server.go` 的 `api := cors(s.requireAuth(s.requireLicense(mux)))`）。
- 任务/agent 侧还有逐 run 的 licenseFn 检查：`agent/zz_delta_0_4_8.go` 的 `checkLicense`，由 `server/task_llm.go` 注入 `SetLicenseCheck(func() bool { return s.m.licenseActive() })`（worker/planner 各一处）。`releaseBypass=1` 时 `licenseActive()` 恒真，所以改 bypass 一处即可；若删 `requireLicense` 中间件，记得保留或去掉 `licenseActive` 的检查。
- `server/license_guard.go` 与 `cmd/artex/license_gate.go` 都只是 0.3.63 去授权后的空实现/占位（`Init3` no-op、`runLicenseCheck` 恒真），不需要改。
- `agent/license_gate.go` 是 0.4.8 delta 的空壳文件（只有文件头，无函数），不是有效门禁。
- 视需要关 `gate`（`ARTEX_GATE=off` 即可，不改代码）。

#### B. 任务模型：题目 = 任务
- 复用 `tasks`：`goal` 写「拿到 flag」；`description` 写题面。
- 题目附件：已有 `/api/workspace/upload` 与 `chatupload`（scope=task → `<workDir>/tasks/<id>/uploads/`）；每个 task 的工作目录已有（`agent/worker.go ensureRunDir` → `data/tasks/<taskID>/i<intentID>`）。
- 建议新增 `challenge_id / flag_regex / flag` 字段或 `ctf_challenges` 表（schema.sql + db 层），供前端/校验/统计用。
- 前端 `createTaskReq` 增加 ctf 字段（`server/server.go` 的 `createTaskReq` + `db/tasks.go` / db 层）。

#### C. flag 机制（核心新增）
- 新增工具 `submit_flag`（`agent/tools.go` 或新文件，挂到 `WorkerTools()`/`PlannerTools()` 与 `db/tools` 种子）：校验格式/正则、去重、写库，并触发 `notifyFinding` 或直接挂到 goal 证据。
- 新增 `flags` 表或复用 `findings`（vulnclass=flag）；建议独立表，避免与漏洞报告混淆。
- planner 的 `prove_goal` 允许以 flag 作为证据；或新增 `goal_met` 的 CTF 版本。
- 若接入线上平台，再写「flag 提交 API」客户端（需要平台地址/凭证配置）。

#### D. 分类路由：扩展 chainskel 与技能
- `agent/chainskel/chainskel.go`：`Categories` 增加 `crypto / misc / forensics / osint`；`keywordRules` 加关键词；新增 `crypto.md / misc.md / forensics.md / osint.md`（`go:embed *.md` 自动收录）。
- `agent/tools.go add_intent` schema 的 `chain_tags` enum 文本、`db/tools_seed_048.go add_intent` 的 schema 都要同步（否则 DB 覆盖的旧 schema 仍只列 9 类；改库需更新 tools 行或 `RefreshToolDefaults`）。
- `server/skill_category.go` 的分类列表补 CTF 类。
- 新增 CTF 技能到 `runtime/skills/`（可把本会话的 `ctf-*` 技能体系移植过去），并在 `db/db.go builtinSkillVisibility` 绑定给 worker/pentest/planner。

#### E. Prompt 重写（四套 + 专家）
- 改 `agent/promptcatalog.go`（种子）+ 同步 `runtime/defaults.sql` 与 `data/deploy-defaults.json`（否则首启覆盖）。
- 必改正文：
  - `goalsDefaultTmpl`：目标 = 取得 flag；不要登记资产范围（`goalsScopeTail` 可删/改）；不要操作约束（CTF 无）。
  - `plannerDefaultTmpl`：从「资产/scope/内网」改成「题面/附件/类别/flag」；仍保留「唯一意图生成者」「发现驱动」。
  - `workerDefaultTmpl`：去掉授权边界、内网纪律、落马/会话登记等固定尾；改成 CTF 执行纪律（读题→分析→验证→提交 flag）。
  - `mainagent/pentest`：改成 CTF 交互语境。
- 代码固定尾中与 CTF 冲突的建议按 `agentKey` 开关：`workerIntranetRules / workerShellOpportunityRule / workerSessionLedgerRule / workerTrafficBlock`、`constraintBlock`、`artifactSpec`（artifact 保留，路径可用）。
- 注意 `renderSystem` 的变量目录（`Goal/AssetSummary/DataDir/Now/ProxyAddr/WorkerName/Intranet...`）；改模板变量要同步 `agent_prompt_vars` 种子（`db/db.go`）与前端变量校验。

#### F. 工具补强（CTF 专用）
- 本地分析：确认并注入 `shell` 类型工具清单（`gdb / objdump / readelf / strings / binwalk / radare2 / rizin / python3 / z3 / sage / nc / socat / openssl / checksec / qemu / ltrace / strace` 等，按实际安装）；可写在 `db/tools` 的 `kind=shell` 行，或由 `autobind` 扫描。
- 脚本运行：已有 Bash/Python（`server/customtool.go execPython` 与 `data/tools/python313`）；需要更强的隔离可加容器化（见 §13.3-H）。
- 网络靶场：CTF 远程题常见 nc/http。复用 `WebFetch` 与 Bash 即可；RoE 要放开（见 G）。
- 可选：`read_challenge`、`list_provided_files`、`flag_status` 等语义化工具，减少模型自由发挥。

#### G. 安全闸适配
- `settings.roe_enforcement` 设 `off`（或改 `guard/roe.go` 在 CTF 模式下不校验）。
- `db/db.go` 的内置 intercept rules 会拦 `DELETE`、批量 clear、管道外传等，CTF web 题可能用到 DELETE；建议 CTF 模式不 seed 或在启动时禁用相关行（`intercept_rules.enabled=false`）。
- `intercept_enabled_tools` 与 `llm_judge` 默认关/按需。
- `egress guard`（挡敏感指纹）与 CTF 不冲突，可留。
- 反测绘 `gate` 用环境变量关即可。

#### H. 预算、并发与隔离
- 每任务 worker 数（`tasks.worker_count` / 全局 `workers` 设置）建议 CTF 默认 1~2；`agents.max_turns`（worker 60）与 `run_seconds`（worker 2400）可按题限定。
- `seed_first_intent=true` 缩短冷启动。
- **危险点**：Bash 直接在平台宿主机执行，CTF pwn 题会运行不可信二进制/脚本。建议为每题加容器/沙箱（或至少独立用户 + 目录），当前代码没有内置 sandbox（`permission.ModeBypass`，Bash 直接跑）。
- `compaction/coldgraph` 已在，长对话有上下文管理；CTF 短任务可按需关（`noa_compaction=false` 默认）。

#### I. 前端（可选但建议）
- 新建 CTF 专题页（题目列表/flag 状态/题类标签），或最小改动：任务详情加 flag 列与题类字段。
- 现有 `/api/tasks/{id}/...`、`/api/workspace/*`、`/api/llm/*` 等接口可直接复用。
- 若改 `web/`，必须 `npm run build:static` 并覆盖 `server/webui/dist` 后重新构建二进制（`-tags embedui`）。

#### J. 种子与部署默认
- 改完 `agent/promptcatalog.go` 后，新库会 seed 新 prompt；**老库不会覆盖**（`SeedPrompt` 逻辑 + defaults.sql 条件）。
- `runtime/defaults.sql` 与 `data/deploy-defaults.json` 是部署者覆盖层：CTF 版建议从零重写或删除导入逻辑（`server/seeddefaults.go`），并清掉 `settings['deploy_defaults_applied']`。

### 13.4 具体文件改动清单（建议顺序）

| 优先级 | 文件 | 改什么 |
| --- | --- | --- |
| P0 | `server/license.go`（或构建 ldflags） | 去 license 门 |
| P0 | `source/go.mod` + 安装 Go | 能编译 |
| P0 | `runtime/defaults.sql`、`runtime/data/deploy-defaults.json` | 清 Windows/渗透 prompt 默认，避免覆盖 |
| P0 | `agent/promptcatalog.go`、`agent/worker.go`、`agent/planner.go`、`agent/goals.go`、`agent/mainagent.go` | CTF 提示词 |
| P0 | `db/db.go builtinSkillVisibility` | 绑定 CTF 技能 |
| P1 | `agent/tools.go`（+ 新增文件）`WorkerTools/PlannerTools` | `submit_flag` / 题目工具 |
| P1 | `db/schema.sql` + `db/*.go` | `flags` / `ctf_challenges` 表 |
| P1 | `agent/chainskel/`、`agent/tools.go add_intent`、`db/tools_seed_048.go` | 类别扩展 crypto/misc/forensics |
| P1 | `server/skill_category.go` | 技能分类 |
| P1 | `runtime/skills/`（新增 ctf-* 技能） | 知识注入 |
| P2 | `guard/roe.go`、`db/db.go` intercept seeds、`settings` | 放开误伤规则 |
| P2 | `server/server.go`（`createTaskReq` / `createTask`）、`db/tasks.go`、前端 | 题目字段/视图 |
| P2 | `server/engine.go` / `agent/*` | 预算、单 worker 默认、沙箱 hooks |
| P3 | `server/workspace.go`、`server/chatupload.go` | 附件上传/题目目录语义 |

### 13.5 可裁剪（CTF 用不上，保留不影响）

内网/隧道（`tunnel/`、`recon/`、`server/tunnel.go`、`server/intranet*.go`）、C2（`c2/`）、webshell/session、代理池/mihomo、通知渠道（notify）、selfupdate、VPS、payout-flow、云/AD 专项技能。它们按 agent 工具绑定与技能可见性控制，不改也会处于闲置状态，但会占启动/表结构成本。

---

## 14. 风险与坑点

1. **生成器覆盖**：若未来运行 `_tooling/build_recon_043.py`，`source/` 的改动会被 overlay 覆盖；改代码前先确认工作流（本机生成器路径失效，可忽略，但别把重要改动只放在 `_tooling/overlay_043` 之外还不备份）。
2. **种子覆盖策略**：`SeedTool`（`db/tools.go:31`）用 `ON CONFLICT DO NOTHING`（首次写入），改代码种子对**已有库**无效，需要迁移/清表或 `RefreshToolDefaults`（`db/tools.go:106`）；prompt 有 `SeedPromptIfEmpty`（`db/config.go:743`）；`defaults.sql` 又会覆盖 version=1 的 prompt。
3. **DB 工具 schema**：`tools` 表的 schema 覆盖代码默认，改 `chain_tags` 枚举、改工具描述时必须同时处理 DB 行，否则模型看到的还是旧 schema。
4. **前端产物**：`webui/dist` 与 `server/webui/dist` 是两份构建产物；改前端必须重构建并同步，且要 `-tags embedui` 重新编译后端。
5. **默认配置来源是 Windows**：`defaults.sql` / `deploy-defaults.json` 里 worker 提示词写死 Windows/PowerShell，直接跑会误导模型。
6. **Bash 无沙箱**：CTF 恶意附件/二进制会直接在宿主机执行；务必加隔离。
7. **授权**：`releaseBypass` 解决的不仅是启动门——`agent/zz_delta_0_4_8.go:171` 的 `checkLicense` 与 `server/license.go:104/137` 的 `requireLicense/licenseActive` 都看它。若改成删中间件而不是设 bypass，还需同步处理 `server/task_llm.go` 里给 worker/planner 注入的 `SetLicenseCheck`。
8. **E2E/差分脚本**：`_tooling/e2e` 需要原版二进制（不在包内）与 PostgreSQL；mock_llm 可跑 v2 自测，但需要先构建出 `artex`。
9. **Go 版本**：`go.mod` 是 `1.26.10`，交接用 `GOTOOLCHAIN=go1.27.0`；本机需先装 Go，首次构建会联网拉模块（norma 等）。
10. **技能目录嵌套**：`skills/_domains` 是资料，不进 LoadDir 技能列表；CTF 技能要放在 `skills/<name>/SKILL.md` 一级目录。

---

## 15. 下一步建议（按顺序）

1. 安装 Go（apt `golang-go` 或官方 1.27 tarball），在 `source/` 跑 `go build ./...` 验证还原工程可编译。
2. 起 PostgreSQL 库 + 写 `config.json`，用 `-ldflags releaseBypass=1` 构建并启动，确认 `/setup` 可用。
3. 用 `_tooling/e2e/mock_llm.py` 跑通「建任务 → goals → planner → worker → record_fact → prove_goal」最小闭环（不依赖真实 LLM）。
4. 切真实 LLM（DeepSeek/OpenAI 兼容端点），按 CTF 目标重写 prompt 种子，验证单题流程。
5. 加 `submit_flag` + flag 表 + 类别路由 + CTF 技能，做一次完整 CTF 题（如 web/pwn 各一题）端到端验收。
6. 最后处理前端 CTF 视图与部署默认清理。

---

*文档依据：源码静态阅读（source/ 808 个 .go、db/schema.sql、web/）、runtime 资产清点（skills/knowledge.db/cve.db/pocs/tools/nuclei）、以及 `完整包说明.md` / `源码解读与交接清单.md` / `README.md` / `README-linux.txt`。*

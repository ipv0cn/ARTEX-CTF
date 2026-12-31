# ARTEX-CTF 代码地图（CODEMAP）

> 目标：回答"**哪些代码是干什么的、各目录的大致作用**"，并给出面向 CTF 聚焦改造的分级判断。
> 方法：只读审阅（2026-12-30，工作树 `27fd9c85`），未构建、未运行测试、未联网；行号基于当前工作树。
> 明细与证据见 [`docs/review-notes/`](review-notes/) 下的 10 份分组笔记（索引见文末第 8 节）。
> 涉及安全边界的描述均为**现状记录**，不是改动建议——按 [AGENTS.md](../AGENTS.md) 与 [docs/PLAN-ctf-focus.md](PLAN-ctf-focus.md)，任何授权模型或安全边界改动须先提议、获所有者批准。
> **执行状态（2026-12-31）**：本图描述的 `27fd9c85` 之后，P0/P1、P1b、P2、P3 已执行——`screenshots/`、`docker-compose.bench.yml`、`docs/examples/artex.service`、`docs/local-systemd-deployment.md`、`internal/clihelp`、`internal/vedascatalog`（含其残余 `testdata/product.yaml`）、6 个企业向 skills、`web/src/lib/mock` 与 4 个 scripts 已删或已移；**P1b：`web/src/i18n/` 空壳已移除**（`3affb2c6`，129 文件，`t()`/`intlLocale`/`direction` 全部内联，可见英文文案未变）；**P2：非 CTF 外围与 CVSS 已整块删除**（`92a83f70` 190 文件、`c8a96d10` web 三页、`2b039487` web 字段）——`chatbridge/`、`notify/`、`extension/`、`deploy/helm`、`cvss/` 与 ScopeSentry 同步（`server/sync_scopesentry.go` + `/api/sync/*` + 占位播种）**目录已不存在**，`/api/*` 约 354→338 条；保留：`findings.cvss_vector` 列与旧迁移（不加新迁移）、已配置的 ScopeSentry MCP 行、`chat_bridge*`/`notification*` 表、`sandbox/kube.go` 后端、`report/` 本体；`chatbridge/outbound.go`+`url_credential.go` 迁为 `internal/textsafe/`，notify 的掩码与发现状态辅助迁为 `server/secret_mask.go` 与 `db/finding_status.go`；**P3：JEPA 世界模型已整块移除**（`dc1ba1a0`——`jepa/`、`jepa_service/`、`server/jepa.go`、`/api/jepa/*`、compose/Dockerfile/release 矩阵、`ARTEX_JEPA_*` 与 web 卡片；`ShapeOf` 抽为 `internal/httpfingerprint`；表与 `0039` 迁移保留），**LLM 录制与上下文遥测已移除**（`bd84c51b`——`llm_record` 设置、`/api/llm/records*`、LLM Recording 页、`llm_context`、`llmrec` 捕获与其 OTLP；`llmrec` 仅留计量，保留 `llm_usage`、`/api/tokens/*`（含迁入的 `by-model`）与 `telemetry/`；修复提交 `4a3e833e`、`647e6d60`）。**P3 第二批：全局资产拦截与企业管理已移除**（`696443bd` 全局资产拦截、`d98825fa`/`92b55699`/`4269ef01` 公司 DB 层/服务端/前端、`ce68e36d` 资产拦截测试；新迁移 `0051_company_scope_expand_task_scope.sql` 只把 operator 已批准公司授权对应的 `task_scope_egress` 冻结快照展开为任务级 `task_scope` manual 行，此后 egress 仅由任务级 operator scope 及既有授予路径产生；任务级 `task_intercept_rules` 及编辑器、never 列表、target gate block、egress deny、共享匹配器 `db/asset_intercept_match.go`、`asset_intercept_rules`/`companies`/`company_scope` 表与旧迁移（含 `0026`）、`assets.company_id` 等列保留停写、不 drop）。后续补记：`127f1891`（MCP 公司工具/参数）、`8c0833f0`（benchmark 脚本改用 task scope，`scripts/xbow_bench.py` 去 `--company-id`）、`52b681c4`（db 剩余公司读路径：lessons 公司归属、`FindingFilter.Company`/`FindingStatsForCompany`、`FindingAssetNode.CompanyID`）；**compose 收敛为单文件并删除 `egress-guard`**（`3c63789e`：六个 overlay 删除、`docker-compose.yml` 成唯一 Compose 文件，Ghidra 改 `COMPOSE_PROFILES=ghidra` profile，`egress-guard/` 与 `-export-egress-guard-scope` 等删除；`ARTEX_EGRESS_NET` 保留）；**Compose 改为单容器并移除宿主 `docker.sock` 与 runner 服务**（`3eefc317`：`docker-compose.yml` 只剩 `postgres`/`artex`/`ghidra`(profile)，删除 `artex-runner`/`artex-worker`/`artex-egress-proxy` 服务、`ARTEX_DOCKER_SOCK` 挂载、`ARTEX_RUNNER_*`/`ARTEX_CAPTURE_*` 与 `runner-net`/`egress-net`/`capture-net`；compose 显式 `ARTEX_SANDBOX=off`，代码默认仍 `required` fail-closed；sandbox/runner 源码保留但需自备 runner，单容器模式无 per-task 隔离）；**sandbox 运行时与 runner 服务已整体删除**（`389c82d6`：删除 `cmd/artex-{runner,egress-proxy,exec-wrap,mcp-bridge,nmap}`、`docker/Dockerfile.{runner,worker,egress-proxy,mcp-rea}`、`sandbox/rea/` 与 runner/worker/kube 等实现，`sandbox/` 缩为共享安全类型 `policy`/`never`/`validate`/`types`/`adb*`，`agent/sandbox.go` 重写为本地执行核心，`ARTEX_SANDBOX*`/`SandboxRequired()` 移除；保留 `landlock/`（仅策略模型）、`path_access`/`task_path_scope`、target gate、egress deny、`task_scope_egress` fail-closed、operator scope 审批、never、intercept、认证密钥、`ARTEX_EGRESS_UPSTREAM_PROXY` 录制代理能力；不再支持自备 runner）；**P3 剩余研究/实验件删除**（`fd4da760`，285 文件 / 约 6.1 万行：coverage/frontier 套件与 4 条覆盖路由、影响 oracle（`negation_audit` 留核心）、dreamer/noa/puct/toolrag/tournament/triage/RSI lessons/task outcome、噪声节流层 `traffic/{pace,stagnation,target_health,target_ban,bash_preempt,latency_oracle}.go` 与 `server/{stagnation,target_ban,target_health_probe}.go`、A 类残留文件与已废 env；`task_mode` 仅 `goal`/`ctf`；旧表/旧迁移保留停写；docs 专属文件 `dreamer-*.md`/`RSI.md`/`rsi-lessons.md` 已删）。逐条状态与提交号见 [SLIMMING-PLAN §0.5](SLIMMING-PLAN.md)。本图的行号、行数与目录清单是**基线快照**，不随这些提交刷新（§2 中描述 `companies`/`company_scope`、`add_company_scope`/`list_companies` 与全局 `asset_intercept_rules` 的基线条目已过时，现状以本行与 SLIMMING-PLAN §0.5 为准）。

---

## 1. 项目定位与技术栈

- **是什么**：ARTEX 是一个自托管、LLM 驱动的自主渗透测试平台（"Autonomous penetration testing that keeps its receipts."）。不是聊天套壳扫描器：planner 把目标拆成 intent，worker 用真实工具执行，结果写回**两张图**（全局资产图 + 每任务探索图），finding 必须绑定 MITM 录到的真实请求/响应作证据，自主动作过 scope 规则、审批门与预算。
- **本 fork 目标**：**CTF**。已完成的 P1（构建期下载词表）、P2（Docker-only、放弃多语言）见 PLAN；P3（目录归置）未开始；P4（归档）保留但列为"需优化的第一步"。
- **技术栈**：Go 1.26（module `github.com/Autumn-27/artex`）；前端 Next.js 16 / React 19（`web/`，静态导出后嵌入 Go 二进制，`-tags embedui`）；存储 PostgreSQL；流量录制用内嵌的 `go-mitmproxy` + SQLite 索引 + 内容寻址 blob；模型侧经 `norma` SDK 接 Anthropic/OpenAI 兼容端点或本地模型；部署为 Docker Compose（panel + postgres + runner + 每任务 worker/egress-proxy）。
- **体量**：工作树约 49 MB（含 `.git` 约 98 MB）、3073 个受版本控制文件、40+ 顶层目录；首轮统计的源码（.go/.ts/.tsx/.js/.py/.sh 等，含测试）约 90 万行。最大块：`server/`(600 文件/178k 行)、`agent/`(465/165k)、`db/`(369/98k)、`traffic/`(215/94k)、`web/`(438/83k)、`intercept/`(113/48k)、`codegraph/`(71/43k)、`sandbox/`(122/42k)。
- **特别注意的两个结构事实**（与"有子包"的直觉不同）：
  - `agent/` 是**一个扁平 package**（无子目录），164 个非测试文件 71.8k 行，另 92.5k 行（56%）是测试；场景件与核心循环没有包边界。
  - `server/` 几乎所有文件平铺（`perm/` 是唯一子包；`webui/dist` 是构建产物目录，仓库内不存在）。

---

## 2. 顶层目录与文件作用总览

### 2.1 核心运行链（CTF 必须保留）

| 目录 | 作用（一句话） | 体量 | CTF 核心 |
|---|---|---|---|
| `agent/` | **智能体层**：planner（拆目标发 intent）、worker（执行单 intent）、mainagent（人机对话）、goals（目标分解）三个 LLM 循环；领域工具注册与封装、双图写回、闸门守卫、sandbox/egress 强制点、认证矩阵/协议探针、制品摄取 | 465 文件 165k 行 | ✅ 是 |
| `server/` | **唯一进程入口层**：把 db/traffic/intercept/agent/sandbox 装配成单二进制，对外暴露 JSON HTTP + SSE API（静态统计约 **354 条**运行时路由）与内嵌静态控制台；任务/审批/证据/工作区/浏览器/LLM 配置等全部 HTTP 门面 | 600 文件 178k 行 | ✅ 是 |
| `db/` | **PostgreSQL 数据源与仓储层**：schema.sql + 54 个版本化迁移；资产图（`assets` 单表）、每任务探索图（`explorations`/`exploration_nodes`/`exploration_edges`/`exploration_anchors`）、findings/证据绑定、审批与 scope、用户会话、LLM 配置、用例/覆盖度等 | 369 文件 98k 行 | ✅ 是 |
| `traffic/` | **录制型 MITM 代理与流量存储**：go-mitmproxy 代理、SQLite 索引 + 内容寻址 blob + FTS5、留存/删除/归档/HAR、回放与改写规则、WS/SSE 与原始 wire 录制、被动信号/攻击面对比分析工具 | 215 文件 94k 行 | ✅ 是 |
| `intercept/` | **工具调用审批门**（PreToolUse hook 的策略实现）：regex/argv 规则、LLM 兜底裁判、target gate（scope/pin/豁免/审批）、dial/redirect 复核（`PinnedDialer`/`RedirectCheck`）、stateful guard、风险评分 | 113 文件 48k 行 | ✅ 是（红线） |
| `sandbox/` | **执行隔离与出口策略的唯一实现**：runner HTTP API（Bearer）+ Docker/K8s 后端 + `EgressPolicy`（allow/deny/never/DNS pin/CONNECT/SOCKS5/panel-dial）+ ADB 过滤 + exec 校验 | 122 文件 42k 行 | ✅ 是（红线） |
| `guard/` | PreToolUse 钩子**装配层**：内置 deny → 规则 → LLM judge → target gate → stateful baseline → advisor，严格取最严；策略数据在 `intercept/`+DB | 9 文件 3k 行 | ✅ 接线必须留 |
| `landlock/` | 内核 Landlock LSM 绑定 + worker 文件系统白名单（`WorkerPolicy`）；额外授权只能 read/write，`/app /data /keys /root` 永不可授权 | 11 文件 1.5k 行 | ✅ 是（红线） |
| `evidence/` | **证据链**：sha256 内容寻址 blob、finding/traffic 事务绑定（跨任务拒绝、decoy 剔除）、PoC bundle（密钥参数化）、离线 ZIP 校验 | 14 文件 10k 行 | ✅ 强烈保留 |
| `oob/` | 自托管带外验证：HMAC token 探针 + 纯 Go HTTP/DNS 监听，task 隔离、纯内存 | 6 文件 3k 行 | ✅ 是 |
| `wire/` | **原始 HTTP/1.1+H2 收发**（非 net/http 规范化）+ 走私/竞态/WAF 差分原语；安全依赖注入的 dialer | 17 文件 8.9k 行 | ✅ 核心武器 |
| `web/` | Next.js 面板：静态导出 `web/out` → `server/webui/dist`，`-tags embedui` 内嵌；所有数据经 `/api/*` 调后端 | 438 文件 83k 行 | ✅ 主体 |
| `llmpool/` `llmpolicy/` `llmrec/` | 模型故障转移链+熔断/限流；端点策略（厂商亲和/额度/拒绝/兼容重试）；用量记账、上下文遥测、可选全量录制 + OTel | ~1.2k 行 | ✅ 运行必需 |
| `config/` | config.json + env 加载、DSN 组装、KeyDir/SkillDir、日志 Redact 脱敏 | 13 文件 | ✅ 是 |
| `openapi/` | 安全解析 OpenAPI 3.x/Swagger 2.0 为扁平操作清单给 agent 工具用 | 4 文件 | ✅ 有用 |

### 2.2 情报与内容库（场景相关）

| 目录 | 作用（一句话） | 体量 | CTF 判断 |
|---|---|---|---|
| `sourceintel/` | 从 Web 源码/OpenAPI 提取路由、鉴权提示、危险 sink（`artex.source_surface.v1`）；**同时是全项目共享的脱敏/遮罩库**（`RedactSecrets`/`Mask`） | 29 文件 16k 行 | ✅ 高（Web 源码题）；不能整体移走 |
| `codegraph/` | 11 种语言的函数级源码索引：符号查询、调用图、污点切片、缺守卫矩阵、git 变更面；纯内存、不执行代码 | 71 文件 43k 行 | 高（Web 审计）；但强依赖 `sourceintel`；`gitobj`/`diff*` 可裁 |
| `binaryintel/` | 纯 Go 读 ELF/PE/Mach-O 元数据（加固检查、导入分类、节熵、工具链、端点/密钥预览），不反汇编、不调外部工具 | 16 文件 8.2k 行 | 高（Pwn/RE 前置）；PE/Mach-O 视题 |
| `android/` | **纯 Go 离线 APK 静态分析库**（二进制 manifest/DEX/签名存在性/split），CLI `artex-android-surface` 输出 JSON 供 `ingest_android_surface` | 10 文件 7.4k 行 | APK 题有用；P3 候选移入 `plugins/` |
| `ghidra/` | `ghidra-headless-rest` sidecar 瘦客户端（上传二进制异步分析，禁代理、同源重定向） | 3 文件 1k 行 | RE 场景；P3 → `plugins/ghidra/` |
| `knowledge/` | 内嵌 ATT&CK 706 + WSTG 133 + CWE 956 只读查询（`knowledge_lookup` 工具） | 13 文件 0.4k 行 | 轻，可留 |
| `enrich/` | 引擎侧非 AI 资产补全：DNS 解析（dnsx，**面板直出**）与 HTTP 探测（经录制代理），写回资产图 | 8 文件 2k 行 | 中（侦察便利）；DNS 出口边界敏感 |
| `mcphttp/` | 远程 MCP 客户端（Streamable HTTP / 旧版 SSE）+ 拨号级 SSRF 护栏（拒回环/元数据） | 13 文件 3k 行 | 可选集成 |
| `jepa/` `jepa_service/` | **默认关闭的可选"世界模型"评分 sidecar**：shadow 只记录，active 只对 WebFetch 单次拦截并生成建议 hint；PyTorch 推理/训练/权重下载 | 26+19 文件 | ❌ CTF 用不到（但 `ShapeOf` 被 traffic/wire/server 复用，需先解耦） |
| `skills/` | 23 个 `SKILL.md` 技能定义（运行时挂载 `./skills:/app/skills`） | 53 文件 5k 行 | 分类保留（见 §6） |
| `sidequestion/` | `/btw` 操作者插问：从 agent 上下文快照回答，挂起 intent 直到回答 | 12 文件 2k 行 | 体验件，可留 |

### 2.3 入口、构建、部署与运维

| 目录/文件 | 作用（一句话） | 备注 |
|---|---|---|
| `cmd/` | **基线 13 个入口二进制（后删 5 个 runner/沙箱入口，见执行状态行）**：`artex`（面板+内嵌UI）、`artex-runner`（唯一持 docker.sock，:8789+token）、`artex-egress-proxy`（每任务出口代理）、`artex-exec-wrap`（worker PID1/kill-uid/Landlock 包装）、`artex-nmap`（经代理扫描 shim）、`artex-adb`/`adb-broker`/`adb-relay`/`android-surface`（Android 场景件）、`artex-mcp-bridge`（MCP 容器 socket 桥）、`artex-mcp-server`（外部 stdio 入口）、`artex-archive-check`、`artex-evidence-verify`（离线证据校验，两者不进镜像） | 43 文件 11.6k 行 |
| `Dockerfile`（根） | **面板镜像唯一构建入口**（web→go build→tools 钉版/词表→runtime，删全镜像 setuid） | 437 行 |
| `docker/` | runner / worker / egress-proxy / jepa / mcp-rea 五个 Dockerfile + playwright npm 锁 | 7 文件（**现仅 `Dockerfile.android` + `playwright/`**，见执行状态行） |
| `build.sh` | 唯一发布构建路径（前端→嵌 UI→交叉编译→zip+SHA256 原子回滚） | 347 行 |
| `install.sh` / `update.sh` | 首装/升级向导（Docker 或本地 go build 两路；**会 `curl get.docker.com \| sh`**） | 尽力而为（P2 后非支持目标） |
| `start.sh` / `start.bat` | 守护重启循环 + SIGTERM 转发（容器 ENTRYPOINT） | 82/42 行 |
| `docker-compose.yml` + 8 个 overlay | 基线 postgres+artex+runner（runner-net/egress-net/capture-net 三网）；overlay：sandbox、desktop、orbstack、selinux、egress、ghidra、jepa、**bench（引用 git-ignored 文件，死配置）** | GHCR 预构建经 `.env` 四变量启用；**后已收敛为单文件 `docker-compose.yml`（见执行状态行）** |
| `deploy/` | Helm chart（K8s：panel+postgres+runner+kube 后端） | Docker-only 下存废待定 |
| `scripts/` | 开发/验证（dev.sh、verify.sh）、运维（backup、rotate-secrets、reset-password）、构建测试、benchmark（xbow）、杂项 | 49 文件 14k 行 |
| `docs/` | 57 份文档：架构/运维/沙箱/流量证据/场景 sidecar/企业向 + 两份规划 `PLAN-ctf-focus.md`、`ctf-mode.md` | 索引见 07 笔记 |
| `requirements/` | Dockerfile 用的 pip 全哈希锁 | 3 文件 |
| `screenshots/` | 13 张 README 截图 | P3 → `docs/images/` |
| `.github/` | CI（go 检查/分片测试/govulncheck/shell/helm）、release（GHCR 5 镜像矩阵+多平台 zip+SBOM）、dependabot、bot/stale | 随 P3 联动 |
| `.agents/` | 1 个 git-commit 技能（`skills-lock.json` 锁定） | 保留 |

### 2.4 周边能力（企业/运营向）

| 目录 | 作用（一句话） | 体量 | CTF 判断 |
|---|---|---|---|
| `archivestore/` | S3 兼容**冷任务归档**客户端（375 行实现 + 1210 行测试）；默认 `ARTEX_ARCHIVE_STORAGE=local` 时零参与；存的是任务整包 tar.zst（workspace/transcripts/spill） | 6 文件 1.6k 行 | P4 保留，列为优化第一步 |
| `notify/` | **出站**通知 9 通道（钉钉/飞书/企微/Telegram/Slack/Teams/Line/email/webhook），带掩码/SSRF 守卫/限速 | 48 文件 11.8k 行 | 低频，可缩编 |
| `chatbridge/` | **入站** IM 操作（Telegram 长轮询、任务命令、远程审批按钮 nonce） | 13 文件 3k 行 | 低频，可移 integrations |
| `report/` `cvss/` | findings 渲染（Markdown/CSV/JSON，含注入防护）；CVSS v3.1 评分 | 13+2 文件 | 企业交付向；CTF 降级保留 |
| `egress/` | **不是出口授权**：平台 HTTP 的噪声/限速/退避治理器（令牌桶、抖动、并发、429/503 退避、缓存）；默认 off | 12 文件 2.7k 行 | 可关 |
| `egress-guard/` | 可选主机 netfilter 方案（dnsmasq+ipset+DOCKER-USER），与 per-task 代理重叠 | 12 文件 1.3k 行 | **已删除（`3c63789e`）**；出口边界由 per-task 代理承担 |
| `hardening/` | 5 条可选 intercept 规则（第三方代码前人工批准），自称 tripwire 非边界 | 4 文件 | 可选、默认不播种 |
| `telemetry/` | OTel（OTLP/HTTP）trace 导出，默认 off | 3 文件 | 默认 off，可留 |
| `internal/` | clihelp（**双语残余**）、dataenvelope（不可信输出消毒）、homoglyph、managementnet（管理网段判定）、proxyguard、testnet、vedascatalog（企业漏洞目录） | 18 文件 | 混合；vedascatalog 偏企业 |
| `extension/` | MV3 Chrome 插件：`chrome.debugger` 录标签页流量 → POST `/api/traffic/ingest`；同步 cookie/认证头到服务端仅内存会话库 | 8 文件 7.4k 行 | 人工运营型；Web CTF 价值有限 |
| `.env.example` | 配置面唯一清单（494 行）；不含真实密钥 | — | 保留 |

---

## 3. 运行时主链路（读代码时怎么串起来）

### 3.1 目标 → 意图 → 执行 → 发现（带证据）

```
cmd/artex (main.go) → server.NewManager → server.New → HTTP :8787（+ MITM :8788）
  │
  ├─ Web UI / 浏览器扩展 ──HTTP/SSE──> server/（约 354 条路由，Bearer 鉴权）
  │
  ├─ 创建任务：server.createTask → db 写 tasks/scope/seed goals + 探索图 explorations
  │
  ├─ Engine.Run（server/engine.go）起 planner 循环 + N 个 worker goroutine
  │     ├─ goals 角色：set_goals / set_constraints 拆目标
  │     ├─ Planner.Plan（agent/planner.go）读资产图 → 发 intent（探索图节点）
  │     └─ Worker.Execute（agent/worker.go）领 intent → 调工具 → 写事实回探索图
  │
  ├─ 工具执行的两条路径：
  │     ├─ Bash/py_exec → agent/sandbox.go → runner /v1/tasks/{id}/exec（Bearer）
  │     │      → [已删除] Docker exec artex-exec-wrap → worker 容器（uid 10001、只读 rootfs、internal 网络）→ egress 代理
  │     └─ 平台自有 HTTP（WebFetch/RawHTTP/enrich/…）→ 本地执行 + EgressPolicy（sandbox/policy.go）判定/PinnedDial
  │
  ├─ 出口：单容器产物直接出网（容器即边界）；记录链：traffic 录制代理 artex:8788（`ARTEX_EGRESS_UPSTREAM_PROXY` 仍可配）→ 真实目标
  │
  ├─ 流量落库：traffic/traffic.go record() → SQLite 索引 + blob + FTS → observers
  │      → 被动信号/攻击面/因果/planner 线索
  │
  ├─ finding：agent report_finding → db.RecordFindingTx
  │      → evidence.Store.prepare（校验 task 归属 + incomplete=0，复制 body 快照）
  │      → finding_traffic_bindings 绑定 → 之后删原始流量不影响证据
  │
  └─ prove_goal：纯 Go 证据审查（agent/goal_gate.go），flag{...}/uid=... 被当一等能力证据
```

关键入口（详见各笔记）：
- 装配：`server/server.go:278 New`、`server/manager.go:626 NewManager`、`server/routes.go:23 handle`、`agent/assembly.go:66 AugmentTools`（唯一工具装配出口）。
- 模型调用：`server/task_llm.go` 选 profile + 装 provider；`agent/provider.go:729` 构造 HTTP 客户端；`llmpool.Pool.Stream/Complete` 做故障转移；`llmrec.Recorder` 包在最外层记账。
- 证据与流量：`traffic/traffic.go:489 Open`、`traffic/traffic.go:1245 record`、`evidence/store.go:146 prepare`、`db/finding_traffic.go:553 RecordFindingTx`。

### 3.2 安全链（"命令进来"到"连接出去"）

```
工具调用
 ├─ guard/guard.go:105 preToolUse
 │    · 顶层 JSON 重复/折叠键 → 直接 block
 │    · 内层工具取最严决策（ExecuteExtraTool 不可逃逸）
 │    · 内置 deny 底线 → 持久化工具人工审批 → intercept 规则 → LLM 兜底裁判
 │    · → target gate（默认关！）→ stateful baseline → advisor
 ├─ intercept/：argv/regex 规则（allow 严格单命令；deny/ask 剥 wrapper 递归 payload）
 ├─ target gate（intercept/target_gate.go:231 CheckTargets）
 │    · 未批准域名不解析 DNS（防外带）；失败关闭；未覆盖目标 → RequestTargets 审批
 │    · 审批（server/intercept.go:434 Decide）才建 pin；超时永不 pin
 ├─ 真正建连：PinnedDialer（fresh 解析、只拨比对过的 IP）+ RedirectCheck（逐跳复核）
 └─ 出口：sandbox/policy.go:1500 resolveAndCheck → :1795 DialPinned（代理容器内再判一次）
```

---

## 4. 核心模块内部分簇

### 4.1 `agent/`（扁平单一 package，按文件名前缀聚簇）

| 簇 | 行数 | 作用 | CTF |
|---|---:|---|---|
| 装配与工具注册 | 14.9k | 工具表组装、DB 只能改描述/默认值（handler 永远在代码）、文件工具 confine、不可信内容信封 | ✅ 核心 |
| 双图写回与知识推导 | 12.7k | record_fact/report_finding/insert_assets、无模型重算攻击态/能力链/覆盖率/冷压缩 | 混合 |
| 闸门与守卫 | 9.1k | 反空转（antipoll/failloop）、常量答案、覆盖率门、目标证据审查（goal_gate）、影响 oracle | 混合 |
| 核心循环 | 8.1k | planner 事件驱动规划、worker 单 intent 执行、mainagent、goals | ✅ 核心 |
| sandbox / egress / 审批 | 7.7k | 容器执行、egress 代理 dial、Landlock 授权、tmux shell + `rm -rf /` 兜底（`sandbox_shell.go` 4,637 行 AST 走查器——安全件，不可精简） | ✅ 红线 |
| 认证与协议探针 | 6.8k | AuthMatrix 越权矩阵、JWT/OIDC/GraphQL、RawHTTP/RaceHTTP | ✅ |
| 扫描器与制品摄取 | 6.5k | bbot/nmap/apk/ELF/源码/OpenAPI 离线解析 | 部分 |
| Provider 与上下文 | 5.6k | provider 配置、Bedrock 网关、NOA/dreamer/tournament 实验件（**已删 `fd4da760`**）、**ctf_mode** | 混合 |
| 其他 | 2.0k | budget、poc_repair、spill 等 | ✅ |

要点：
- **`ctf_mode` 已存在且不越红线**：`agent/ctf_mode.go`（57 行）+ `db.TaskModeCTF`；只关节奏门（frontier gate、gate_constant 严格度、fact→finding 阻断、reporter 自动跑），注释明写不改 scope/egress/credential/sandbox。
- **`worker.go:955 PermissionMode: ModeBypass`**：Norma SDK 自带批准层被刻意旁路，全部边界由 ARTEX 自己的 hooks（network_access/path_access/sandbox/egress）实现。
- 依赖单向无环：agent 引 db 214、intercept 54、traffic 47、sandbox 40…；下层零 import `artex/agent`。`archivestore/` 被 agent 引用 0 处。
- **不能假设存在** `agentic_guards.go`/`adversarial_gate.go`：只有同名测试，adversarial 是 prompt 层。

### 4.2 `server/`（177 个非测试文件 71.8k 行；约 354 条路由）

主要功能簇（详见 [02-server.md](review-notes/02-server.md)）：装配与生命周期；路由与权限（每条路由必须登记权限，缺失即 403，缺权限注册即 panic）；认证与会话；任务生命周期；人在环审批（intercept/ask_operator/chatbridge_approvals）；scope/target gate/egress；资产与发现；findings 工作流；探索图/活动流/SSE；流量证据（HAR/replay/rewrite/hooks/ingest）；共享浏览器+CDP；净室复测；上传与工作区；Agent 控制台；工具与 MCP；LLM 配置与池；OOB/DNSLog/SSRF 验证；执行隔离与进程；交付物/报表；归档（含 S3）；IM 出站/入站；覆盖度/PUCT/lessons/JEPA/dreamer 等研究件；平台杂项。

- 鉴权链：`securityHeaders → limitRequestBody → cors → requireAuth → requirePerm → handler`；`/api/auth/` 前缀由 `requireAuth` 豁免，但 change-password/logout 各自再 authenticate；全仓 Public 路由仅 7 条。
- 会话**只认 Bearer**，cookie 永不是会话；JWT 密钥在 `ARTEX_JWT_KEY_DIR`，DB 读失败一律 fail closed。
- 权限只有 Public/Authenticated 两级，**单 operator 模型**（无角色）。
- 目标审批真正阻塞在 `intercept` 包，server 只是决策门面；`allow_egress` 仅在 allowed+有 taskID 时同事务提升 pin 为 task scope；远程审批按钮一次性 nonce，看不到完整依据只给 Block 不给 Allow。
- `ctf_mode` 在 server 侧是 5 个分支点（`server/ctf_mode.go` 15 行 + engine/stagnation/conversations），**没有 CTF 专用 API**。

---

## 5. 安全边界现状（红线清单）

> AGENTS.md：scope、target gate、egress、sandbox/landlock、intercept、认证、密钥的改动必须先提议获批。以下是现状与强制位置（准确描述，非建议）。

| 边界 | 实现位置 | 强度 / 默认 | 关键事实与已知面 |
|---|---|---|---|
| **scope（授权范围）** | DB `task_scope.approved_by_operator` → `server/sandbox.go:340` → `SandboxRunInfo` → `sandbox/policy.go:1500 resolveAndCheck`/`:1795 DialPinned` | 强（独立代理容器内判定）；无批准 scope 即 default-deny | `db/task_scope.go:5-8` 注释：`task_scope` 是覆盖度/查询用，**not enforced**；真正 egress 白名单是 operator 批准且未 `expanded` 的 `task_scope` 行（`db/task_scope_egress.go` 的 `TaskEgressGrants`；公司授权已由迁移 `0051` 展开为这类行，`task_scope_egress` 表停写）。**Turbo 自动把新资产升为 approved_by_operator=true**（`db/turbo.go:265`）——唯一自动放宽 scope 的通道，仅被 never 列表与 block 规则拦。 |
| **target gate（目标审批门）** | `guard/guard.go:300-403` 编排；`intercept/target_gate.go:231 CheckTargets`、`target_request.go:135 RequestTargets`、`target_dial.go:46 PinnedDialer`、`target_redirect.go:39 RedirectCheck` | 中（用户态检查）；**默认关闭**（`guard/guard.go:199-202` 需 `scope.Enabled()`）；开启后 fail-closed | gate 批准**不扩权**（`sandbox/policy.go:196` 文案明说）。未批准域名不解析 DNS（防外带）；dial 时 fresh 解析只连比对过的 IP；`derived` 豁免是唯一不比较分支。已知局限：URL 规则按原文匹配（编码/大小写/动态构造可绕过）。 |
| **egress（出站）** | `sandbox/policy.go`（唯一判定）；`sandbox/proxy.go`；`sandbox/never.go`；`sandbox/panel_dial.go`；`sandbox/upstream.go` | 强；代理是独立容器、worker 任务网 `internal:true`、无第二条路由、只有代理可写 `/audit` | `never` 列表含 RFC1918?（默认拒内网/回环/link-local/IMDS/多云的清单）+ NAT64/6to4。`CheckPinned` 永不放宽。**不覆盖**：UDP/ICMP 不中继；SOCKS5 流量不进记录代理（只有 egress 审计无 traffic 证据）。`egress/` 包**不是**授权，只是噪声治理。 |
| **sandbox（已删除）** | `sandbox/` 仅剩共享安全类型（`types.go`/`policy.go`/`never.go`/`validate.go`/`adb*.go`）；`agent/sandbox.go` 为本地执行核心 | **无 per-task 隔离**：容器即边界（`389c82d6` 移除 runner/worker/egress-proxy/exec-wrap 与 `ARTEX_SANDBOX*`） | agent 命令以受限 uid（`-exec-uid`/`-exec-gid`，默认 10001）在 `artex` 容器内执行；面板侧 target gate/egress deny/never/operator scope 仍约束工具拨号；不可再自备 runner 恢复 per-task 隔离。 |
| **landlock（仅策略模型）** | `landlock/`（`Policy`/`Rule`/`Access`、`Restrict`/`ABI`、`ValidateGrantPath`）；调用方 `agent/path_access.go`、`db/task_path_scope.go` | **不再对命令执行内核 Landlock**（`artex-exec-wrap`/runner 已删）；`path_access` 为审批/记录流程（`/api/tasks/{id}/path-scope`） | 审批记录在 `task_path_scope`，不改变容器内文件权限；`/app /data /keys` 等仍由文件权限与 executor uid 保护。 |
| **intercept 强规则** | `intercept/intercept.go:1558 Match`、`:1841 HandleAsk`；`argv.go:78 ParseSimpleCommand`、`argv_compound.go:2389 wrapperSpecs`、`alwaysallow_denylist.go:16` | 强；规则库不可读/坏 deny/ask 规则 fail-closed | allow 严格单简单命令（pipeline/重定向/`sh -c`/wrapper/展开不继承 allow）；deny/ask 递归剥 wrapper（含 `gosu`/`su-exec`/daemontools，commit d49aed2f）且"可能匹配"降级为 ask；`alwaysAllowDenylist` 硬编码拒绝给解释器/nmap/ffuf/sqlmap/wget 等建 allow。stateful guard 默认开（~10k 行）。 |
| **认证与会话** | `server/auth.go`、`perm/perm.go`、`routes.go`；`sandbox/runner.go:80`（全端点 bearer 常量时间）；`panel_dial.go:103` | 强；7 条 Public 路由；HS256 JWT + `user_sessions` 行 + password_version 撤销代 | 只认 Bearer；改密同事务递增版本+撤会话；登录限流按客户端桶；CORS 严格同源；SSE 每事件重跑 sessionOK。权限仅两级（单 operator）。 |
| **密钥** | DB 加密列 `db/secrets.go:79-102`（AES-256-GCM，AAD `table.column`，`enc:v1:`）；密钥来源 `ARTEX_SECRET_KEY` 或 `secret.key`；`server/env_scrub.go`、`isolation_unix.go`、`sandbox/validate.go:105` | 多层叠加（加密列+env 清理+文件权限+Landlock 拒 `/keys`+容器不挂面板数据） | 库里已有密文但无钥则拒绝启动。已知可见面：上游/ADB 代理凭据在 runner/egress 代理 env（`docker inspect` 可见）；`ARTEX_SANDBOX=off` 时无 Landlock；`llm_records` 开启后 prompt/工具结果**明文入 PG**（不在加密列）；**模型出口不受任务 egress/target gate 约束**（`agent/provider.go:729-754` 面板直连 base_url/proxy）；`enrich` DNS 从面板直出。 |

**证据链**：`evidence/` 内容寻址 blob + 事务绑定（`WithEvidenceTx`/`LockTaskEvidenceTx`，跨任务拒绝、decoy 剔除）；流量留存删除（`traffic.DeleteOlderThan` 等）只删 traffic 自身数据，**不动已绑定证据**（body 是拷贝）；离线校验 `cmd/artex-evidence-verify`（内部一致性可被重造，真确认真实性需独立 SHA-256 pin + ed25519）。

---

## 6. CTF 视角分级

### 6.1 直接有用，保留并优先修（CTF 核心）

- **agent 循环与工具**：planner/worker/mainagent、双图写回、attack_state（无模型重算）、`chain_perceptor`/`expgraph_planner`（能力链/"缺一个前置条件"推导）、`auth_matrix`（IDOR/越权矩阵）、`probe_jwt/oidc/graphql`、`wiretools` RawHTTP/RaceHTTP、antipoll/failloop/gate_constant、budget/host_budget、auto_checkpoint、poc_repair。
- **已有 CTF 模式**：`agent/ctf_mode.go` + `db.TaskModeCTF`（只关节奏门，不动边界）；`goal_gate.go` 已把 `flag{`/`uid=` 当一等能力证据。后续 CTF 化应沿用"新增 mode 关节奏，而不改 `network_access`/`path_access`/`sandbox` 判定"。
- **流量与证据**：MITM 录制主链路、SQLite+blob+FTS、evidence 绑定、被动信号/攻击面（signals/surface/ai_surface/causal/recon）、对比工具（state_twin/identity_diff/blind_diff/access_replay/probe_compare）、Replay、改写规则、HAR、`wire/` 全套、`oob/`。
- **安全执行层**：sandbox 契约、`policy.go` 的 never/management/local-interface、任务网 internal+独立代理、Landlock 机制与 refused roots、runner/面板鉴权、env 黑名单、kill switch（`--kill-uid 10001`）。
- **面板与配置**：Tasks/任务详情、Chat、Findings、Traffic、Commands、Workspace、Intercept/Approvals、Assets、System(Settings/LLM/Agents/Skills/Tools)、Logs；`openapi/`、`knowledge/`、`enrich/`、`skills/` 里 CTF 相关项（api-recon/api-security/bbot-recon/nuclei-scan/playwright-cli/finding-evidence/third-party-code-review/rea/ghidra/binary-security-review/codeaudit/greybox-source/homoglyph）。
- **共享浏览器 + ask_operator**：验证码/OTP 人工接管；OOB/DNSLog；工作区分片上传。
- **`sourceintel` + `codegraph` + `binaryintel`**：Web 源码审计与二进制快速画像的直接生产力。

### 6.2 可精简 / 降优先级（企业渗透、合规、运营、研究件）

| 对象 | 位置 | 说明 |
|---|---|---|
| 覆盖率账本全套 | `agent/coverage*.go`、`frontier_gate.go`、`discovery_gate.go`、`server/coverage_frontier.go` | **已删除（`fd4da760`）**；coverage 模式、覆盖/前沿 API 与 UI、报告 Coverage/Residual 段一并移除 |
| 影响 oracle 三件套 | `agent/impact_oracle.go`/`impact_judges.go`/`impact_race.go`/`negation_audit.go` | **已删除（`fd4da760`）**：`record_finding` 不再 refuse/doubt，`clean_room_replay` 去 `ImpactShown` 判定；`negation_audit` 保留核心、去 frontier 计数 |
| 公司/资产归属 | `companies`/`company_scope`、`add_company_scope`/`list_companies` | **已整块移除**（`d98825fa`/`92b55699`/`4269ef01`/`52b681c4`；MCP 见 `127f1891`，benchmark 脚本见 `8c0833f0`）；egress 现只由 operator 批准的 `task_scope` 行产生（旧公司授权由迁移 `0051` 展开），表与列保留停写 |
| 通知 / IM | `notify/`(9 通道)、`chatbridge/`、server 的 notify/chatbridge 文件 | CTF 低频；可缩编为 webhook/email 或移 integrations（前端页面同步下线） |
| 报表 / CVSS | `report/`、`cvss/`、`report_state`/`finding_verification` 状态机 | CTF 焦点是 flag 证据链而非企业报告；保留降级 |
| 状态护栏与噪声层 | `intercept/stateful_guard*`（~10k 行，默认开）、`traffic/stagnation.go`/`target_health.go`/`target_ban.go`/`bash_preempt.go`/`pace.go`、`egress/` | **噪声/节流档已删除（`fd4da760`）**：`traffic/{pace,stagnation,target_health,target_ban,bash_preempt,latency_oracle}.go` 与 `server/{stagnation,target_ban,target_health_probe}.go`；必要能力迁入 `traffic/{body_diff,proxy_hooks,bash_calls}.go` 与 `server/{host_signals,traffic_links,target_probe}.go`；`egress/` 保留；`stateful_guard` 保留 |
| 研究/benchmark 件 | `jepa/`+`jepa_service/`、`dreamer*.go`、`noa*.go`、`tournament.go`、`puct.go`、`lessons.go`(RSI)、`toolrag.go`、`triage.go`、`noise.go` | **已删除（`fd4da760`；jepa 此前 `dc1ba1a0` 已删）**；旧表/旧迁移保留停写、不 DROP；LLM `llm_usage` 计量保留 |
| LLM 运维面 | `llmpool` 失败转移+熔断、`stall_escalation`、`task_llm.go` chain/rotate、`llm_retry_policy`、`llm_context` 默认开 | CTF 通常 1–2 个 profile；`llm_usage` 保留（预算） |
| 其他运营件 | `clean_room*`（默认关）、HAR/归档 undo、`proxy_pool`/`proxy_check`、`internal/vedascatalog`、legacy token 分支（`legacyTokenOK`） | 可按需精简 |
| 特定 benchmark 适配 | `server/target_fingerprint.go:35` 硬编码 `gablewrick`/`bb arena` 等靶标名 | "伪装成 CTF 的靶机适配"，建议单独定去留 |
| 前端可精简 | `web/` 的 Notify/ChatBridge/Sync(ScopeSentry) 页面、mock 模式（`NEXT_PUBLIC_MOCK=1` 会绕过登录）、Dashboard | 与后端移出联动 |
| `internal/clihelp` | 仍产出双语 banner/帮助串 | P2 尾巴 |

### 6.3 P3「特定场景目录移出仓库根」候选（PLAN 表 + 本轮补充）

PLAN 已列：`jepa/`+`jepa_service/`（或删）、`ghidra/`、`android/`、`binaryintel/`、`codegraph/`（待议）、`extension/`、`chatbridge/`、`notify/`、`deploy/`、`screenshots/`、根 `Dockerfile`（暂留）。

本轮补充/修正：
1. **P3 表格漏了散在核心包里的场景件**：
   - `sandbox/` 内的 ADB 三文件（`adb_allow.go`/`adbfilter.go`/`adbproto.go`）、`sandbox/rea/`、`sandbox/mcp.go`/`docker_mcp*.go`，随 `android/` 一起移；
   - `sandbox/kube.go`+`kube_client.go`（约 2.7k 行）与 `deploy/helm`：Docker-only 下建议整块移出或删（PLAN 未提 K8s 后端）；
   - `cmd/artex-adb*`/`artex-android-surface`（4 个 cmd）随 android。
2. **`docker-compose.bench.yml`**：引用 git-ignored 的 `Dockerfile.bench`/`bench/`，fresh clone 无法运行——死配置可直接删。
3. **P2 尾巴**：`docs/examples/artex.service`、`docs/local-systemd-deployment.md`、`internal/clihelp` 双语残余。
4. **`codegraph/` 不能简单整体移走**：`sourceintel` 的 `RedactSecrets`/`Mask`/`BoundSnippet`/`LanguageOf`/`SkipDir` 被 `notify/`、`server/`、`openapi/`、`evidence/`、`agent/` 全局依赖；`codegraph` 又依赖 `sourceintel`。建议把共享脱敏函数拆成内部小包，或保留 `sourceintel` 在根。
5. **`jepa/` 删除前需解耦**：`jepa.ShapeOf` 被 `traffic/causal.go`、`traffic/bash_preempt.go`、`traffic/recon.go`、`wire/attack_v2.go`、`server/stagnation.go` 复用；可先把 Shape/sketch/canon 抽成独立内部包。
6. **`android/` 非"纯移动"**：牵动 `agent/android_ingest_tool.go`、`binaryintel/strings.go`（`IsThirdPartySDKHost`）、`cmd/artex-android-surface`、`skills/android-{surface,device}`、`docs/android.md`、`Dockerfile.worker`、`db/android_frontier.go` 与 `coverage_frontier` 的 `android_apk` profile。
7. **`agent/` 扁平包是 P3 真实前置成本**：场景工具与核心循环无包边界，移走 `tools_ghidra.go`/`android_ingest_tool.go`/`binary_ingest_tool.go` 需改 `tools_insert.go:904 WorkerTools()`、`toolcatalog.go` 种子、以及 `ToolSet` 一串 Set 方法——先做一次"按簇拆子包"的中性重构更稳。
8. **联动清单**：`release.yml` 仍构建推送 `artex-jepa` 镜像；`.env.example` 有 `ARTEX_JEPA_IMAGE`；CI 有 `extension/test/*.test.mjs` 的 node 测试；`docker-compose.yml` 的 `build.context: .` 硬依赖根 `Dockerfile`；`sandbox/dockerfile_pins_test.go` 校验两份 Dockerfile 的钉版一致。
9. **测试体量**：agent 测试占 56%（文件名与实现不同名，删块前需建"测试→簇"映射）；extension 5.2k 行测试；删改动前先跑对应测试（本轮未跑）。

### 6.4 需所有者裁决的红线冲突/待定项（不顺手改）

1. **Turbo 自动放宽 scope**（`db/turbo.go:265`）：CTF 是否默认关 Turbo，或仅允许 public IP 自动升批准？
2. **Landlock 默认 `enforce` 可降级**：是否把 fork 默认改为 `required`（加强方向，仍需批准）。
3. **target gate 默认关闭**（`guard/guard.go:199`）：是否显式打开为 CTF 默认"每题一审批"？
4. **`ARTEX_CTF_STRICT`**（`agent/gate_constant.go:74/99`）：它是 `ARTEX_GATE_CONSTANT_STRICT` 的别名（"更严格"），与 `TaskModeCTF`（"更宽松"）同名异义，需消歧。
5. **`llm_records` 明文落库**、**插件 `redactHeaders` 默认关**（明文 Cookie/Authorization 入 SQLite）：是否改默认（属边界/密钥改动）。
6. **`ARTEX_WORKER_KVM`** 不该出现在 CTF 默认配置（会 widen sandbox）。
7. **`archivestore/` S3 后端**：是否拆子包/去 aws-sdk 依赖、回读校验是否可选（P4 优化，波及 `server/task_archive_remote*.go`、`go.mod`、compose env、`cmd/artex-archive-check`）。

---

## 7. 与文档/规划的差异与纠正

| 文档说法 | 代码事实 |
|---|---|
| `docs/ARCHITECTURE.md:111` "~270 routes" | 静态统计约 **354 条**运行时 `/api/*` pattern（345 个单次注册 + `side_questions.go:371` 的 3×3 循环展开 9 条；P0 已修正文档） |
| ARCHITECTURE.md Package map | 缺 `archivestore`、`cvss`、`telemetry`、`chatbridge`、`internal/*` 行；archivestore 全文 0 次提及；P4 优化前应先补 |
| PLAN P3 候选只列顶层目录 | 场景件散在 `sandbox/`（ADB/REA/MCP/kube）、`cmd/`（4 个 Android 命令）、`agent/`（扁平包内工具文件）与 `db/`（android_frontier/coverage profile）；PLAN 未覆盖 |
| PLAN "P2 放弃多语言" | 基线时 `web/src/i18n/locales` 词典机制已删，但 `web/src/i18n/index.ts`（27 行 `t()` 直通占位）仍在、全站 100+ 文件仍 import，`internal/clihelp` 仍有双语串；**两者现均已删除**（`19e57dcb`、`3affb2c6`），此项漂移已闭合 |
| `docs/ctf-mode.md` 列出的关闭项 | 多于 `agent/ctf_mode.go` 实际；另一半分支在 `server/`（engine/stagnation/conversations），**没有一个共同可审计入口** |
| 任务书直觉"agent 有子包、有 agentic_guards.go/adversarial_gate.go" | `agent/` 无子目录、扁平单包；`agentic_guards.go`/`adversarial_gate.go` 不存在（仅同名测试/纯 prompt 层） |
| `docs/ARCHITECTURE.md` 信任边界叙述 | 与代码总体吻合，但要注意：**target gate 默认关闭**、**模型出口不经任务 egress/审批**、**`task_scope` 不是强制边界**（真正强制是 operator 批准且未 expanded 的 `task_scope` 行，由 `db.TaskEgressGrants` 读出）——这三点文档不醒目 |

---

## 8. 审阅笔记索引与局限

| 笔记 | 覆盖 | 行数 |
|---|---|---:|
| [01-agent.md](review-notes/01-agent.md) | `agent/` 核心循环、工具、双图写回、守卫、边界现状 | 202 |
| [02-server.md](review-notes/02-server.md) | `server/` 路由（约 354 运行时 pattern）、鉴权与审批、功能簇、CTF 视角 | 188 |
| [03a-db.md](review-notes/03a-db.md) | `db/` 表分组、两张图与锚点、加密列、scope/egress 落库 | 92 |
| [03b-traffic-intercept.md](review-notes/03b-traffic-intercept.md) | `traffic/` 录制/留存/证据、`intercept/` target gate/argv/launcher 剥离 | 173 |
| [04a-web.md](review-notes/04a-web.md) | `web/` 页面簇、API 契约、嵌入机制、i18n 残留核实 | 121 |
| [04b-ext.md](review-notes/04b-ext.md) | `extension/` 插件、`android/` APK 静态分析 | 101 |
| [05-sec.md](review-notes/05-sec.md) | `sandbox/landlock/guard/egress*/hardening/evidence/oob/wire` 机制与强制点 | 229 |
| [06a-llm.md](review-notes/06a-llm.md) | `llmpool/llmpolicy/llmrec/jepa*/mcphttp/openapi/knowledge/enrich/ghidra` | 126 |
| [06b-intel.md](review-notes/06b-intel.md) | `codegraph/sourceintel/binaryintel` | 89 |
| [07-ops.md](review-notes/07-ops.md) | `cmd/` 13 二进制、`archivestore/`、构建部署、文档与 skills 索引、周边 | 146 |

**局限**（如实标注）：
- 全部为**静态只读**审阅：未构建、未运行任何测试、未启动服务或沙箱、未联网；行号对应审阅时工作树。
- 超大模块采用"结构统计 + 核心文件抽样 + 跨目录 grep 反查"方法，未逐文件通读；各笔记第 7 节列出了未展开的疑问点（如 `sandbox_shell.go` 的 shell AST 走查器需独立安全评审、chain_perceptor/expgraph_planner 算法未深读、stateful guard 未逐条验证等）。
- 改动任何代码前请以源码与测试为准，并遵循 [AGENTS.md](../AGENTS.md) 的红线流程。

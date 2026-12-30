# 实施改动方案（CTF 解题 Agent）v1.0

> 状态：**实施依据**（设计已确认，不再讨论选项）。
> 输入：docs/07 v0.3（架构）、docs/08（硬停止）、docs/09（题目管理）、docs/10（UI 确定版）、ADR 0002（保留 ARTEX 架构）。
> 目的：把已确定的架构/后端/前端改动拆成可执行的阶段、文件级清单、接口契约与验收。

---

## 0. 已确认决策（确认清单）

| # | 决策 | 结论 |
| --- | --- | --- |
| A1 | 总体架构 | 保留 ARTEX 整体架构与 Agent 设计（双图、Engine、goals/planner/worker/mainagent/auto/pentest、工具/技能/MCP、shell sessions、后台任务、compaction、hooks）；不删除、不替换（ADR 0002） |
| A2 | 定位 | 专精 CTF 解题的 Agent；比赛运营/平台同步/多模型 racing 不进第一版 |
| A3 | 题目与尝试 | **Challenge（定义）与 Attempt（task）分离**；一题可多次尝试；attempt = task，加 challenge_id/attempt_no |
| A4 | 尝试并发 | **一题最多一个活跃 attempt**（queued/running/paused）；重复开始返回已有 attempt |
| A5 | flag 判定 | 服务端校验；**只存预期 flag 的 SHA-256**；预期 flag 可为空（无预期 flag 走 unverified + 人工确认，比赛未知 flag 不要求预填）；支持多 flag 表结构，默认 required_flag_count=1（第一个 accepted 即停） |
| A6 | 硬停止 | accepted → 同步调用 `Engine.CompleteTaskOnFlag`：CAS→done、取消 exec/runtime、activity；**不靠提示词** |
| A7 | 同题收尾 | 达到 required → 设置 challenge.solved_at，并**停止该题其它活跃 attempt** |
| A8 | 未验证/拒绝 | unverified/rejected 不停止；unverified 由操作员确认后走同一停止函数 |
| A9 | 用户停止 | 新控制动作 `stop`：任务落 `failed` + `terminal_reason=user_stop`；UI 显示"已停止"；可重试 |
| A10 | goals | CTF attempt 直接 seed 单一 goal（"提交本题 flag"）；startTaskEngine 若已有 goal 则跳过 goals LLM；goals 角色保留 |
| A11 | 提示词 | goals/planner/worker/mainagent 默认提示词改为 CTF 版；旧版本保留在版本历史中可回滚 |
| A12 | 工具面 | CTF 默认：DefaultTools + shell sessions + 后台任务 + submit_flag + Skill + MCP（可选）+ 编排/事实工具；渗透专属默认不绑定 |
| A13 | 类别 | 固定枚举 + 别名：web/pwn/rev/crypto/misc/forensics/osint/ai-ml/mobile/blockchain/hardware/ppc；未知映射 misc；原始值存 metadata |
| A14 | 技能 | 导入 12 个 ctf-* 技能（MIT）到 `skills/`；worker/planner/mainagent 默认可见；旧渗透技能默认不绑定（可开启） |
| A15 | 分类骨架 | chainskel 新增 crypto/misc/forensics/osint/ai 五个 md；其余类别按 misc/rev/meta 路由 |
| A16 | 沙箱 | bwrap：Bash/交互会话在沙箱内；path jail；env 白名单；默认无网（远程题按 challenge 开）；fail closed |
| A17 | 导入 | v1：`challenge.yml`（ctfcli）+ `challenge.json`（NYU/CTF-Dojo，含 sha256_flag）；CTFd/GZCTF API 后置 |
| A18 | 前端路由 | 新建 `/ctf` 区（题单/工作台/题库管理/新建编辑）；`/dashboard` 改 CTF 概览；`/chat` 保留；旧渗透页面保留但默认隐藏 |
| A19 | findings | 保留为"阶段性突破"；flag 是唯一完成判定；写回工具保留 |
| A20 | 目标/需求 | v1 用 connection_info 文本 + 可选 targets JSONB；hints/requirements/subtasks 存 metadata，不驱动 v1 逻辑 |
| A21 | 不删架构 | 不删除/不改写 Engine/planner/worker/双图/工具系统/技能/MCP/shell/压缩/hooks；只做 CTF 语义与默认收口 |
| A22 | 本次不做 | CTFd/GZCTF 同步、赛事/排行榜、动态 flag/容器生命周期、多模型 racing、多租户、benchmark 集成、license 源码改动（本地继续 BYPASS=1） |

> 以上逐项与 docs/07 §6、docs/08、docs/09 §6、docs/10 一致；如有冲突，以本表为准。

---

## 1. 总体改造图

```
前端 /ctf：题单 → 工作台 → 题库管理 → 新建/导入
        │  REST
后端 CTF API：challenge/files/flags/submissions/attempt/import
        │
        ├─ ctf_challenges / ctf_challenge_files / ctf_challenge_flags / ctf_flag_submissions
        ├─ tasks（attempt）：challenge_id / attempt_no / terminal_reason
        │
Engine（现有，不改架构）
   planner（任务树/路线）—intent→ worker × N
        │
   norma agentcore：tools / skills / MCP / compaction / shell_* / 后台任务
        │
   submit_flag（服务端 host tool）→ 校验 → accepted
        │
   Engine.CompleteTaskOnFlag → task done + cancel exec/runtime
        → challenge.solved_at（达到 required）+ 同题其它 attempt 停止
        │
   trace/facts/findings → 工作台/报告
```

---

## 2. 数据库改动

### 2.1 新表（db/schema.sql）

**`ctf_challenges`**

| 列 | 类型 | 说明 |
| --- | --- | --- |
| id | BIGSERIAL PK | |
| title | TEXT NOT NULL | 题名 |
| description | TEXT NOT NULL DEFAULT '' | 题面 Markdown |
| category | TEXT NOT NULL DEFAULT 'misc' | 固定枚举 + 别名 |
| points | INT NOT NULL DEFAULT 0 | 分值 |
| difficulty | TEXT NOT NULL DEFAULT '' | 可选 |
| type | TEXT NOT NULL DEFAULT 'attachment' CHECK IN ('attachment','remote','mixed') | 类型 |
| connection_info | TEXT NOT NULL DEFAULT '' | 连接信息 |
| targets | JSONB NOT NULL DEFAULT '[]' | 可选结构化 target |
| tags / topics | JSONB NOT NULL DEFAULT '[]' | 标签/知识点 |
| source_event / source_year / attribution | TEXT | 来源/作者 |
| flag_format | TEXT NOT NULL DEFAULT '' | 格式（可选，仅展示/校验形状） |
| flag_logic | TEXT NOT NULL DEFAULT 'any' CHECK IN ('any','all') | 多 flag 策略 |
| required_flag_count | INT NOT NULL DEFAULT 1 | 达到数量才算 solved |
| timeout_seconds | INT NOT NULL DEFAULT 0 | 0=不限 |
| worker_count | INT NOT NULL DEFAULT 0 | 0=跟随全局 |
| max_attempts | INT NOT NULL DEFAULT 0 | 0=不限 |
| state | TEXT NOT NULL DEFAULT 'draft' CHECK IN ('draft','ready','archived') | |
| source_format | TEXT NOT NULL DEFAULT 'manual' | manual/challenge_yml/challenge_json/ctfd |
| source_id | TEXT NOT NULL DEFAULT '' | 外部 id（可选） |
| metadata | JSONB NOT NULL DEFAULT '{}' | hints/requirements/subtasks/原始元数据 |
| solved_at | TIMESTAMPTZ | 达到 required 的时间 |
| created_at / updated_at | TIMESTAMPTZ NOT NULL DEFAULT now() | |

**`ctf_challenge_files`**：id、challenge_id（FK CASCADE）、filename、size BIGINT、sha256、storage_path、mime、created_at；
UNIQUE(challenge_id, filename)。

**`ctf_challenge_flags`**：id、challenge_id（FK CASCADE）、kind（v1 static）、expected_sha256 NOT NULL、
case_sensitive BOOLEAN DEFAULT true、required BOOLEAN DEFAULT true、created_at；
UNIQUE(challenge_id, expected_sha256)。

**`ctf_flag_submissions`**：id、challenge_id（FK CASCADE）、task_id TEXT、value_sha256 NOT NULL、
value TEXT NOT NULL DEFAULT ''、verdict TEXT CHECK IN ('accepted','rejected','unverified')、
source TEXT NOT NULL DEFAULT 'worker'、created_at；
UNIQUE(challenge_id, value_sha256)；INDEX(challenge_id, created_at DESC)；INDEX(task_id)。

> value 只在 accepted 时保存（供 UI 显示/写报告）；rejected 只留 value_sha256。

### 2.2 tasks 增量

- `ALTER TABLE tasks ADD COLUMN IF NOT EXISTS challenge_id BIGINT REFERENCES ctf_challenges(id) ON DELETE SET NULL;`
- `ALTER TABLE tasks ADD COLUMN IF NOT EXISTS attempt_no INT NOT NULL DEFAULT 0;`
- `ALTER TABLE tasks ADD COLUMN IF NOT EXISTS terminal_reason TEXT NOT NULL DEFAULT '';`
- 索引：`CREATE INDEX IF NOT EXISTS idx_tasks_challenge ON tasks(challenge_id, created_at DESC) WHERE challenge_id IS NOT NULL;`
- 不新增 task status；用户停止用 `failed + terminal_reason=user_stop`，flag 停止用 `done + terminal_reason=flag_accepted`。

### 2.3 迁移原则

- schema.sql 是幂等的（应用启动 Exec）；新表 CREATE TABLE IF NOT EXISTS，列 ADD COLUMN IF NOT EXISTS，索引 IF NOT EXISTS。
- 一次性数据迁移（现有库的 prompt/技能/工具默认收口）用代码内迁移 + guard（settings 表或固定标记），保证重复启动不重复执行。
- 不删除旧数据；旧任务/旧 prompt 版本保留。

---

## 3. 后端改动

### 3.1 DB 层

| 文件 | 改动 |
| --- | --- |
| `db/schema.sql` | 新表 + tasks 增量 + 索引 |
| 新 `db/ctf.go` | CTF 结构体与 CRUD：Create/Get/List(过滤)/Update/Archive/DeleteDraft；files；flags；submissions；solved；attempt 查询；stats |
| `db/ctf_test.go`（新） | 迁移、CRUD、UNIQUE、flag hash、accepted 计数 |
| `db/tasks.go` | Task 字段 ChallengeID/AttemptNo/TerminalReason；TaskCreateOptions 增 ChallengeID/AttemptNo；创建/扫描/更新；SetTerminalReason |
| `db/db.go` | builtinSkillVisibility 增 ctf-* → worker/planner/mainagent；默认收口迁移 |

**CTFStore（db/ctf.go）关键方法**：
`CreateChallenge`、`GetChallenge`、`ListChallenges`、`UpdateChallenge`、`ArchiveChallenge`、
`AddChallengeFile`、`ListChallengeFiles`、`AddChallengeFlag`、`ListChallengeFlags`、
`SubmitFlag(ctx, challengeID, taskID, value, source) (submission, verdict, requiredReached, challengeSolved, error)`、
`ListSubmissions`、`MarkChallengeSolved`、`ActiveAttempt(challengeID)`、`ListAttempts(challengeID)`、
`ChallengeStats`。

**flag 哈希**：`sha256(normalize(flag))`；case_sensitive=false 时先 lower；不存明文预期。
**导入同步**：按 (source_format, source_id) 或 (source_event, source_year, title) 去重；更新不重复建。

### 3.2 Challenge/API 层（新文件）

| 文件 | 内容 |
| --- | --- |
| 新 `server/ctf_challenges.go` | 列表/详情/创建/更新/归档/删除（draft）；DTO；状态派生；校验 |
| 新 `server/ctf_files.go` | 上传/下载/删除；`run/data/ctf/challenges/<id>/files/`；sha256；文件名/大小校验 |
| 新 `server/ctf_import.go` | challenge.yml（yaml.v3）/challenge.json（NYU/CTF-Dojo, sha256_flag）解析 + 预览 + 冲突处理 |
| 新 `server/ctf_attempts.go` | 开始/停止/重试；一题一活跃；创建 task + seed goal；attempt 列表 |
| 新 `server/ctf_flags.go` | 提交记录/人工确认；调用同一个停止函数 |
| 新 `server/ctf_tools.go` | host tool `submit_flag`；接入 hostTools + 绑定 seed |
| 新 `server/ctf_tools_test.go` 等 | 见 §7 |

**API（在 `server/server.go` 注册）**：

| 方法/路径 | 作用 |
| --- | --- |
| GET `/api/ctf/challenges` | 题单/管理列表（q/category/state/status/solved 分页） |
| POST `/api/ctf/challenges` | 新建（含 flag 写入 hash） |
| GET/PATCH/DELETE `/api/ctf/challenges/{id}` | 详情/编辑/删除（仅 draft） |
| POST `/api/ctf/challenges/{id}/files` | 上传附件 |
| GET `/api/ctf/challenges/{id}/files/{fid}` | 下载附件 |
| POST `/api/ctf/challenges/{id}/flags` | 添加预期 flag（只收 hash 或明文→hash） |
| POST `/api/ctf/challenges/import` | 导入 yml/json |
| POST `/api/ctf/challenges/{id}/attempts` | 开始解题（返回 task_id/attempt_no/status） |
| GET `/api/ctf/challenges/{id}/attempts` | 尝试历史 |
| POST `/api/ctf/challenges/{id}/archive` | 归档 |
| GET `/api/ctf/challenges/{id}/submissions` | 提交记录 |
| POST `/api/ctf/challenges/{id}/submissions/{sid}/verify` | 人工确认 unverified（同一停止函数） |
| GET `/api/ctf/overview` | 仪表盘统计（可选聚合） |
| POST `/api/tasks/{id}/control` | 现有 pause/resume + 新增 `stop` |
| 其它任务详情/活动/意图/对话 | 复用现有任务 API |

**Challenge DTO 增字段**：`status`（draft/unsolved/queued/running/paused/solved/failed/timeout/stopped/archived）、
`active_task_id`、`attempts_count`、`got_flags`、`required_flags`、`solved_at`、`files`（元数据）、`flag_configured`。
**Task DTO 增字段**：`challenge_id`、`attempt_no`、`terminal_reason`。

### 3.3 任务下发 / attempt 生命周期

**开始**（`server/ctf_attempts.go`）：
1. 校验 challenge 存在、state=ready、solved_at IS NULL；
2. 事务内查活跃 attempt（status NOT IN done/failed/timeout 且 challenge_id=该题）；有 → 返回 409 + active_task_id（不建第二个）；
3. `CreateTaskWithOptions`：Name=题名、Description=题面+连接信息、Goal="提交本题 flag"、
   ChallengeID/AttemptNo、TimeoutSeconds/WorkerCount/LLM 链取 challenge 配置；
4. 在探索图写入一个 goal（"提交本题 flag"，origin spawns 关系）；不调用 goals LLM；
5. 启动：复用 `launchTask` → `admitTask` → 现有 Engine；若 LLM 未配置/并发满，走现有排队；
6. 写入 attempt_no；返回 DTO。

**停止**（新 control action）：
- `POST /api/tasks/{id}/control {action:"stop"}`；
- 服务端：`Engine.StopAttempt(taskID, "user_stop")`：
  1. CAS status → failed（SetTaskStatusGuarded）；
  2. 写 terminal_reason=user_stop；
  3. cancelExec(AbortUserStop)（及 runtime 可选）；
  4. activity "用户停止"；
- `stop` 后可重试（新 attempt）。
- 现有 pause/resume 不变。

**重试**：新 attempt（attempt_no+1）；历史保留；仅终态后可重试。

**goal 跳过**：`server/goals.go startTaskEngine`：若 ExplorationStore 已有 goal，则跳过 createGoals；
否则保持原行为（pentest 不受影响）。

### 3.4 flag 硬停止（docs/08）

| 文件 | 改动 |
| --- | --- |
| `agent/cancelcause.go` | 新增 `AbortFlagAccepted`（flag_accepted）、`AbortUserStop`（user_stop） |
| `server/engine.go` | `CompleteTaskOnFlag`：CAS done → terminal_reason=flag_accepted → cancelExec(AbortFlagAccepted) → runtime cancel → activity；`StopAttempt`：failed + reason → cancelExec(AbortUserStop) |
| `server/ctf_tools.go` | submit_flag：校验 → 记录 → accepted 且 required 达到 → CompleteTaskOnFlag；未达 required 不停；然后停同题其它活跃 attempt |
| `server/ctf_flags.go` | 人工确认 unverified 走同一路径 |
| 测试 | 见 §7 |

**顺序**（必须）：先 CAS 终态（status + reason），再 cancel；保证 runIntent 走"任务已终态"分支把 running intent 标 stopped。

**同题其它活跃 attempt**：在 challenge 达到 required（solved_at 首次设置）后，查询同 challenge 的活跃 task，
逐个 `StopAttempt(taskID, "challenge_solved")`（终态 failed + reason challenge_solved）。

**并发**：多个 worker 同时 accepted：submissions UNIQUE + 事务更新 solved_at；只有确实达到 required 的那次触发；
CompleteTaskOnFlag 的 CAS 保证一次；其它 attempt 停止只作用于同题。

### 3.5 CTF 工具、提示词、类别、技能

**工具**：
- `server/ctf_tools.go` 的 `submit_flag` 加入 `hostTools()`；在 tools 表 seed，绑定 worker/planner/mainagent；
- 参数：`flag`（必需）、`reason`（可选，说明来源/证据）；返回 accepted/rejected/unverified 与说明；
- 无 challenge 上下文（非 CTF attempt）调用 → 明确错误；
- 不把 flag 值写入日志/prompt（只记 hash 前 8 位或截断）。

**提示词**：
- `agent/goals.go` goalsDefaultTmpl、`agent/planner.go` plannerDefaultTmpl、`agent/worker.go` workerDefaultTmpl、
  `agent/mainagent.go` mainAgentDefaultTmpl、`agent/promptcatalog.go`：CTF 版；
- 现有 DB 已 seed 旧 prompt：加一次性迁移（guard）把 CTF prompt 版本写入/设为 current；
  旧版本保留（可回滚）；
- 固定尾段（chainskel meta_rules、armor、goaltext）保留；裁剪渗透语义的固定段（scope/资产/授权）。

**类别/骨架**：
- `agent/chainskel/chainskel.go` Categories 增 `crypto`、`misc`、`forensics`、`osint`、`ai`；
- 新增 `agent/chainskel/{crypto,misc,forensics,osint,ai}.md`（场景→判据→转向）；
- 测试更新（合法 tags、骨架加载）。

**技能**：
- 从 `~/.dsh/ctf-skills` 复制 12 个技能到 `src/artex/skills/`（含 MIT 声明/来源）；
- `db/db.go` builtinSkillVisibility：ctf-* → worker/planner/mainagent；可加 auto；
- 默认收口迁移：旧渗透技能在 worker/planner/mainagent 默认不绑定（保留记录，可在技能库开启）；
- 技能目录：`scripts/run-local.sh` 组装 run/skills = 上游 runtime skills + 新增 ctf 技能（符号链接/复制）；
  打包时同样包含（详见 §6）。

**默认工具收口**：
- 按 tools 表 agents 字段：对 worker/planner/mainagent，移除渗透专属工具绑定（sessions/tunnel/C2/VPS/credential/
  traffic/fofa/测绘/马生成等）；保留通用/编排/kb/cve/CTF；
- 用一次性迁移（guard）；工具代码本身保留；
- 具体清单在实施时以 `agent/toolcatalog.go` + `server/agent_bindings.go` + `db/db.go` 的现有 seed 为准。

### 3.6 沙箱（docs/07 §2.5）

| 文件 | 改动 |
| --- | --- |
| 新 `agent/sandbox.go` | `SandboxConfig`、`WrapBashArgv(workDir, cmd, network)`、bwrap 参数；错误/不可用检测 |
| `agent/worker.go` / `agent/planner.go` / `agent/chat.go` | CTF attempt 时挂 sandbox hook；Bash/交互 shell 走 bwrap；工作目录=attempt 目录；env 白名单 |
| 新 `agent/sandbox_test.go` | 参数、path jail、fail closed 测试（bwrap 存在时） |

bwrap 参数基线（已验证方向）：
`--unshare-user-try --ro-bind /usr /usr --ro-bind /bin /bin --ro-bind /lib /lib --ro-bind /lib64 /lib64
--ro-bind /etc /etc --tmpfs /tmp --proc /proc --dev /dev --new-session
[--unshare-net] --bind <attemptWorkDir> <attemptWorkDir> --ro-bind <challengeFilesDir> <challengeFilesDir>
--chdir <attemptWorkDir> --setenv PATH /usr/local/bin:/usr/sbin:/usr/bin:/bin -- /bin/bash -c <cmd>`

- 文件工具 path jail：Read/Write/Edit/Glob/Grep 路径必须在 attempt 目录；题目附件只读；
- shell_* 同样在沙箱内启动（如 SDK 接口无法包裹，写包装器/自定义 shell 打开）；
- 网络：默认 --unshare-net；challenge.type=remote 时按题开启（配置项）；
- bwrap 不存在/失败 → 工具返回错误，不降级到宿主；本地调试可显式关闭（配置/环境变量）。

**题目附件到 attempt**：开始 attempt 时把 challenge files 复制/只读绑定到 `run/data/tasks/<task_id>/challenge/`；
agent 可读，不能改原件。

### 3.7 配置/默认值收口

- CTF attempt 不应用渗透 RoE/intercept 规则（guard 无规则/仅保留安全边界）；
- armor 默认关；不注入渗透类固定提示；
- 本地构建继续 `make build BYPASS=1`（license 源码不动）；
- 旧页面/旧工具/旧技能代码保留；默认隐藏/不绑定。

---

## 4. Agent 架构改动（保持 ARTEX）

| 设计 | 本次改动 |
| --- | --- |
| 双图 | 探索图=CTF 任务树/共享事实；资产图保留（远程 target 可用）；不新增图类型 |
| Engine | 不变；新增 CompleteTaskOnFlag/StopAttempt 两个控制入口 |
| goals | 保留；CTF attempt 直接 seed 单一 goal；startTaskEngine 已有 goal 时跳过分解 |
| planner | 保留；CTF prompt（题型判断/路线/任务树）；chain_tags 用新增骨架 |
| worker | 保留；CTF prompt；工具白名单；submit_flag；沙箱 |
| mainagent/auto | 保留；mainagent 作操作员提示；auto 编程入口不变 |
| pentest/专家 agent | 保留；CTF 默认不绑定渗透工具/技能 |
| 工具/技能/MCP | 保留系统；默认收口 + submit_flag + ctf 技能 |
| compaction/冷摘要 | 保留；不改 |
| interactive shell/后台任务 | 保留；纳入沙箱 |
| 事实/发现/图 | 保留；fact 记录证据；finding 作为突破；flag 单独表 |

---

## 5. 前端改动（按 docs/10，确定版）

### 5.1 路由/导航

- 新路由：`/ctf`（题单）、`/ctf/challenges/[id]`（工作台）、`/ctf/manage`（题库管理）、
  `/ctf/new`、`/ctf/challenges/[id]/edit`；
- `/dashboard` 改 CTF 概览；`/chat` 保留；
- 侧栏重排：工作台 / 题目 / 知识 / 智能 / 运维 / 高级（折叠）；旧渗透页保留 URL、默认隐藏。

### 5.2 新组件（`web/src/components/ctf/`）

`challenge-board.tsx`、`challenge-card.tsx`、`challenge-workbench.tsx`、`challenge-form.tsx`、
`challenge-import-dialog.tsx`、`flag-panel.tsx`、`attempt-list.tsx`、`category-badge.tsx`、`ctf-status-badge.tsx`。

### 5.3 页面/数据

- 题单：类别 tabs + 数量 + 隐藏已解 + 卡片（类别/题名/分值/状态/Flag）+ 搜索/筛选；
- 工作台：题头 + 左题面/附件/目标 + 右状态/Flag/提交历史/任务树/对话/报告 + 尝试历史；
- 题库管理：表格 + 导入对话框 + 编辑/归档/删除；
- 新建/编辑：分区表单；预期 flag password 只写不回显；
- 仪表盘：CTF KPI/类别分布/最近 flag；
- 类型/API：`CtfChallenge`、`CtfAttemptSummary`、`CtfFlagSubmission`；`api.ctf*`；任务控制 stop；
- 刷新：列表有活跃 attempt 时 5s 轮询；工作台 3–5s 轮询 + 活动/SSE；终态停止轮询。
- 构建：`make build-frontend` → `make build BYPASS=1`。

### 5.4 旧页面

- 保留；从导航隐藏；不删除；CTF 页面不显示资产/漏洞/流量/代理等指标。

---

## 6. 文件级改动清单

### 6.1 后端/DB/Agent（src/artex）

| 文件 | 类型 | 改动 |
| --- | --- | --- |
| `db/schema.sql` | 改 | 新表/列/索引 |
| `db/ctf.go` + tests | 新 | CTF store/CRUD/flag/submissions/attempts |
| `db/tasks.go` | 改 | 字段/选项/扫描/terminal_reason |
| `db/db.go` | 改 | skill visibility + 默认收口迁移 |
| `server/ctf_challenges.go` | 新 | challenge API/DTO/状态派生 |
| `server/ctf_files.go` | 新 | 上传/下载/存储 |
| `server/ctf_import.go` | 新 | yml/json 解析 |
| `server/ctf_attempts.go` | 新 | 开始/停止/重试/one-active |
| `server/ctf_flags.go` | 新 | submission/verify |
| `server/ctf_tools.go` | 新 | submit_flag host tool |
| `server/engine.go` | 改 | CompleteTaskOnFlag/StopAttempt |
| `server/server.go` | 改 | 路由 + control stop + 参数 |
| `server/goals.go` | 改 | 已有 goal 跳过分解 |
| `server/dto.go` | 改 | Task 字段（challenge/attempt/terminal_reason） |
| `server/manager.go` | 改 | Task 字段/构造/映射 |
| `server/assembly.go` | 改 | 工具 seed/host 注入/默认收口 |
| `server/orchestration.go` | 改 | hostTools 加 submit_flag |
| `agent/cancelcause.go` | 改 | 新中止原因 |
| `agent/goals.go / planner.go / worker.go / mainagent.go / promptcatalog.go` | 改 | CTF prompts |
| `agent/chainskel/chainskel.go` + 新 md | 改/新 | 类别与骨架 |
| `agent/sandbox.go` + tests | 新 | bwrap |
| `agent/worker.go / planner.go / chat.go` | 改 | sandbox 挂接（按需） |
| `skills/ctf-*` | 新 | 12 个 MIT 技能 |
| `scripts/run-local.sh` | 改 | run/skills 组合 |
| `web/src/...` | 新/改 | 见 §5/§6.2 |

### 6.2 前端（web/src）

- 新路由：`app/(main)/ctf/page.tsx`、`ctf/challenges/[id]/page.tsx`、`ctf/challenges/[id]/edit/page.tsx`、
  `ctf/manage/page.tsx`、`ctf/new/page.tsx`；
- 改：`app/(main)/dashboard/page.tsx`、`navigation/sidebar/sidebar-items.ts`、`lib/types.ts`、`lib/api.ts`；
- 新组件：见 §5.2；
- 新增/修改 API 客户端函数：见 §5.3。

---

## 7. 测试与验收

### 7.1 后端单元/集成

- `db/ctf_test.go`：表/CRUD；UNIQUE；flag hash；submission 计数；solved_at；attempt 查询。
- `server/ctf_challenges_test.go`：创建/列表/过滤/更新/归档；状态派生；导入 yml/json（含 sha256_flag）；
  文件上传/大小/路径；flag 不回显。
- `server/ctf_attempts_test.go`：开始 → task 创建（challenge_id/attempt_no/goal seed）；重复开始 409；
  暂停/继续/停止；重试新 attempt；停止后 terminal_reason。
- `server/ctf_flag_stop_test.go`：accepted → task done/终端；无新 planner/LLM；同题其它 attempt 停止；
  并发 accepted 只触发一次；unverified/rejected 不停止；多 flag 达 required 才停。
- `server/ctf_tools_test.go`：submit_flag 无 challenge 上下文报错；hash 只存；日志不泄露 flag。
- `agent/chainskel tests`：新类别；`agent/sandbox_test.go`：bwrap 参数/path jail/fail closed。
- 现有 `make test` 全绿（回归）。

### 7.2 前端

- `make build-frontend` 通过；页面类型/路由构建通过；
- 手工/浏览器回归（或后续 Playwright）：
  - 题单：类别 tabs、隐藏已解、卡片状态、开始/查看；
  - 工作台：题面/附件/目标/flag 面板/任务树/对话/报告/尝试历史；
  - 题库管理：导入预览、编辑（flag 不回显）、归档/删除；
  - 停止/重试/暂停/继续；accepted 后横幅与按钮禁用；
  - 旧页面隐藏但 URL 可访问。

### 7.3 端到端（mock LLM 优先）

- 建题（web 类，附件 1 个，flag hash）→ 开始 → mock worker 调 submit_flag(正确) → task done、challenge solved、
  无新 activity/LLM 调用；UI 显示已停止。
- unverified 提交 → 人工确认 → 同一停止路径。
- 失败/超时/停止 → 重试 → 新 attempt；历史保留。
- 一题一活跃：第二次开始被拒绝/返回已有。

### 7.4 命令

`make verify`、`make test`（ARTEX_PG_DSN 指向 artex_ctf_test）、`make build BYPASS=1`、
`make build-frontend`、`make run` + `make smoke`。

---

## 8. 实施顺序（可并行，按依赖）

| 阶段 | 内容 | 产出/验收 |
| --- | --- | --- |
| P0 | 冻结文档/契约（本文件 + docs/07-10） | 评审通过 |
| P1 | DB：schema + db/ctf.go + tasks 增量 | 迁移成功；db tests 通过 |
| P2 | Challenge API/文件/导入/flag 设置/列表 DTO | curl/Go 测试通过 |
| P3 | Attempt 生命周期 + stop + one-active + goal seed | 创建/停止/重试测试通过 |
| P4 | submit_flag + CompleteTaskOnFlag + 同题收尾 + 人工确认 | 硬停止测试通过 |
| P5 | CTF prompts + chainskel + skills + 默认工具/技能收口 | 提示/prompt seed 生效；技能可见性正确 |
| P6 | 沙箱 bwrap + 附件只读挂载 + 交互 shell | 沙箱测试通过 |
| P7 | 前端 /ctf 区（类型/API/题单/工作台/管理/新建/仪表盘/导航） | build-frontend + 页面验收 |
| P8 | 端到端（mock + 真实题）+ 回归 + 文档 | 验收通过，make smoke |

依赖：P1→P2→P3→P4；P5 依赖 P1/P3；P6 依赖 P3；P7 依赖 P2/P3/P4；P8 全部。

---

## 9. 风险与回滚

| 风险 | 对策 |
| --- | --- |
| prompt seed 旧库不更新 | 一次性迁移（guard）+ 版本历史；旧版本可回滚 |
| stop 语义混淆 | failed + terminal_reason；DTO 明确；UI 派生显示"已停止" |
| 并发 accepted/停止竞态 | DB 事务/UNIQUE + CAS；CompleteTaskOnFlag 幂等；一次触发 |
| 一题多活跃竞态 | challenge 行锁/事务查询；409 返回 active_task_id |
| 目标/文件路径/逃逸 | path jail；bwrap；文件名白名单；sha256；不跟随符号链接 |
| 沙箱兼容性（shell_*/Bash/Read/Write） | 封装 hook + fail closed；本地调试显式开关 |
| 默认收口误伤旧任务 | 迁移只影响默认绑定；旧任务/旧 prompt 版本保留；提供可开启入口 |
| UI 大改破坏旧页面 | 旧路由保留、仅隐藏导航；先复用组件；分阶段验收 |
| 新表/迁移失败 | schema 幂等；应用启动 Exec；保留手动 SQL 回滚说明 |

---

## 10. 本次不做（再次确认）

- 不删除/不改写 ARTEX Engine、planner/worker、双图、工具/技能/MCP/shell/compaction/hooks；
- 不做 CTFd/GZCTF 同步、赛事/排行榜、多模型 racing、动态 flag/容器生命周期、多租户、benchmark 集成；
- 不改 license 源码（本地 `BYPASS=1`）；不改 upstream；不改旧页面/旧 API（只隐藏导航）；
- 不存预期 flag 明文；不执行导入的 `flag_check`；不把 flag 写进日志。


---

## 11. 实施结果（2026-12-30）

- P1–P8 已完成；代码改动覆盖 DB/schema、CTF store/API、attempt/硬停止、CTF prompts/技能/chainskel、bwrap 沙箱、`/ctf` 前端、脚本与打包。
- `make test`（`ARTEX_PG_DSN=…/artex_ctf_test`）：EXIT 0（agent/db/server 等全部 ok）。
- `go build ./...`、`scripts/build.sh --frontend --bypass`（dist 同步）、`make run` + `make smoke`：通过。
- 独立审查 `review-audit` 的 P0/P1 已由后端/前端修复：工具默认收口启动顺序与持久化、mainagent 沙箱、fail-closed、终态不可复活、CTF 完成门禁、API 字段对齐、前端契约/zip 宣称/已解重试/password/title。
- 已知限制：真实 LLM 端到端待操作者；MCP 未逐工具沙箱化；一题一活跃未做多实例真实并发集成测试；平台校验 API（CTFd/GZCTF）v1 未接入（无预期 flag 走人工确认）；zip 导入 v1 不支持；静态导出 >200 id 兜底路由。
- 详细验收记录见 `docs/00-status.md`。

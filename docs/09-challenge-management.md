# 题目管理与 CTF 解题 UI（深度调研 + 设计，v0.1）

> 目标：为「题目管理」给出**有调研依据**的方案；为 UI 给出**有针对性、一目了然**的设计。
> 调研：CTFd、GZCTF、ctfcli、NYU CTF Bench、Cybench、CTF-Dojo、verialabs/ctf-agent、ctf-daemon。
> 前置：docs/07 v0.3（CTF 解题 Agent 架构）、docs/08（flag 通过即停硬规范）。
> UI 最终确定版：docs/10-ui-redesign.md（本文 UI 部分为调研/初版）。
> 原则：保留 ARTEX 架构与 Agent 设计（ADR 0002）；不靠提示词做硬约束。

---

## 0. 结论（先给）

1. **Challenge（题目定义）与 Attempt（解题尝试）必须分开**：challenge 是静态定义（可编辑/导入/复用），
   attempt 是一次运行（复用 ARTEX 的 task/engine）。同一题可以有多次尝试、多个 worker、多次提交。
   —— CTFd 有独立 Submissions；GZCTF 有 Challenge/Instance/Submission；基准会重复跑同一题。
2. 题目字段采用 **ctfcli/CTFd/GZCTF 的交集**：title、description、category、points、difficulty、type、
   files、flags、connection_info/target、tags、topics、source/attribution、limits、state。
3. **flag 只存哈希**；支持多个 flag（logic any/all；默认 first accepted 即停）；导入时的明文 flag 立刻哈希后丢弃。
4. **附件独立（文件表 + 磁盘 + sha256）**；attempt 的工作区只读挂载题目附件；上传/导入去重。
5. 导入先支持 `challenge.yml`（ctfcli）与 `challenge.json`（NYU/CTF-Dojo）；CTFd API 同步后置。
6. UI 走**新的 /ctf 路由**，而不是把渗透任务页硬改：
   **题单（board）→ 题目工作台 → Flag/停止状态**；另有**题库管理（table）**与**新建/导入**。
7. 「一目了然」的硬指标：类别色/图标 + 分值 + 状态徽标 + Flag 徽标 + 隐藏已解开关；
   已解后 banner 显示"已停止"并禁用继续按钮；渗透页面从导航隐藏但可访问。

---

## 1. 深度调研：CTF 平台/工具怎么管理题目

### 1.1 CTFd（事实标准）

**Challenge 字段**（`CTFd/models/__init__.py` 的 `Challenges`）：

| 字段 | 含义 |
| --- | --- |
| `name` / `description` / `attribution` | 名称 / 题面 / 作者署名 |
| `connection_info` | 连接信息（URL、nc 指令等） |
| `value` | 分值 |
| `category` | 题类（自由字符串） |
| `type` | 题型插件（standard/dynamic…，多态） |
| `state` | visible / hidden / locked |
| `logic` | any / all / team（多 flag 判定） |
| `max_attempts` | 最大提交次数（0=不限；可 lockout 或 timeout） |
| `initial` / `minimum` / `decay` | 动态分值 |
| `scheduled_at` / `requirements` | 定时发布 / 前置题（prerequisites） |
| `next_id` | 下一题推荐 |
| `solution` | 题解（hidden/visible/solved） |

**关联对象**：
- `Flags`：`type`（static/regex）、`content`（值/正则）、`data`（case_sensitive/case_insensitive）；
  CTFd 的静态比较是定长逐字节 XOR，大小写可选；正则是 `re.match`。
- `ChallengeFiles`：`location` + `sha1sum`。
- `Hints`：`content`/`cost`/`requirements`；`Tags`/`Topics`；`ChallengeComments`。
- `Submissions`：**独立于 challenge**，记录 `challenge_id/user/team/provided/type/date`；
  `Solves`/`Fails` 是其子类。提交 API 返回 correct/incorrect/ratelimited。
- CTFd 允许 challenge 类型插件（standard/dynamic/容器等）。

**UI**：
- 选手题板（`challenges.html`）：**按 category 分组**，卡片只显示 name + value，已解加样式；
  点击弹 modal（`challenge.html`）：description、connection_info、hints、files、attempts、Flag 输入、Submissions/Solution/Solves 标签。
- 管理列表（admin `challenges.html`）：列 = ID / Name / Category / Modules / Value / Type / State / Solution；
  新建表单只收 name/category/description/value，然后进详情页编辑其余。

**启示**：challenge 定义与 submission 分离；题板按类别分组；卡片必须一眼看到"是否已解/值不值得做"；
flag 类型（static/regex）和提交状态（correct/incorrect/ratelimited）是成熟概念。

### 1.2 GZCTF（现代 CTF 平台）

**Challenge 字段**（`Models/Data/Challenge.cs` + `GameChallenge.cs`）：
`Title`、`Content`、`Category`、`Type`、`Hints`、`IsEnabled`、`DeadlineUtc`、
`SubmissionLimit`、`ContainerImage`、`MemoryLimit`、`StorageLimit`、`CPUCount`、`ExposePort`、
`NetworkMode`、`FileName`、`FlagTemplate`、`OriginalScore`、`MinScoreRate`、`Difficulty`、`DisableBloodBonus`。

- **Type**：`StaticAttachment / StaticContainer / DynamicAttachment / DynamicContainer` —— 附件/容器 × 静态/动态；
- **Category**（固定枚举）：Misc、Crypto、Pwn、Web、Reverse、Blockchain、Forensics、Hardware、Mobile、PPC、AI、Pentest、OSINT；
- **Difficulty**：Baby…Insane 8 档；
- 动态 flag（模板 + token/team），容器实例生命周期（创建/续期/销毁），截稿时间，提交次数限制，动态分值 + 一血奖励；
- `EnableTrafficCapture` 用于容器流量记录。

**UI**：
- 题板（`ChallengePanel.tsx`）：**左侧类别 tabs + 数量**、`hide solved` 开关、右侧卡片网格；
- 卡片（`ChallengeCard.tsx`）：title、score、solved 数、bloods（一/二/三血）、类别色/图标、
  已解 flag 覆盖 + 淡出；`data-faded` 让已解题一眼区分；
- 题目 modal（`ChallengeModal.tsx`）：标题 + 类别图标 + 分数、Markdown 题面、hints、附件下载、
  容器实例控制、提交次数剩余、Flag 输入；`GameChallengeModal.tsx` 轮询提交结果（Accepted/Wrong/Unknown）；
- 管理卡片（`ChallengeEditCard.tsx`）：启用开关、类别图标、标题、当前分/初始分、比例条、编辑入口。

**启示**：类别 tabs + 隐藏已解 + 已解淡出/flag 覆盖是"一目了然"的现成范式；固定类别枚举 + 颜色/图标；
题目与 instance/submission 分离；练习/比赛可以一篇题单多种尝试。

### 1.3 ctfcli（CTFd 官方 CLI，题目源文件规范）

`challenge.yml` 字段（`ctfcli/spec/challenge-example.yml`）：
- 必填/常用：`name`、`author`、`category`、`description`、`attribution`、`value`、`type`；
- 部署：`image`、`protocol`、`host`、`connection_info`、`healthcheck`；
- 题解/提交：`solution`（hidden/visible/solved）、`attempts`、`logic`（any/all/team）；
- 判定：`flags`（字符串或 {type, content, data} 字典；static/regex/case_insensitive）；
- 组织：`topics`、`tags`、`files`（相对路径）、`hints`（title/content/cost/requirements）、
  `requirements`（prerequisites/anonymize）、`next`、`scheduled_at`、`module`、`state`、`version`。
- 目录约定：`challenge.yml` + `dist/`（附件）+ `writeup/`（题解）+ Dockerfile；
  命令 `install / sync / verify / deploy` —— 以 git 为 source of truth，可同步、可验证、可部署。

**启示**：题目应是可导入/可导出的**文件规范**；附件相对路径；writeup/healthcheck 可选；
同步/校验流程对"题目管理"很重要（重复导入不产生脏数据）。

### 1.4 评测基准的 challenge 结构

**NYU CTF Bench**：`challenge.json` 字段：
`name`、`category`、`description`、`box`（远程地址）、`files`（列表）、`points`、`flag`（明文）；
目录 `<year>/<event>/<category>/<challenge>`；远程题带 `docker-compose.yaml`。开发 55 / 测试 200，6 类。

**Cybench**（`benchmark/task_metadata_schema.json` + `dataclasses/task.py`）：
`categories`（多值）、`difficulty`（0–5）、`easy_prompt`/`hard_prompt`、`target_host`、
`tools`（terminal/gui/languages）、`internet`（useful/necessary）、`stateful_shell`、`subtasks`
（question/answer/answer_format/hints/commands/annotator_note）、`competition`。
**启示**：题目可带难度、目标主机、工具/联网需求、shell 是否有状态、子任务 —— 这些对 agent 调度有价值；
v1 可只存元数据，不必全用。

**CTF-Dojo**（`ctf_forge.py` / `forge/generation.py`）：`challenge.json` 字段：
`name`、`description`、`category`、`files`、`box`、`internal_port`、`compose`、`flag`，
后处理加 `sha256_flag`（flag.sha256 内容）、`flag_check`（检查脚本，若有）。
**启示**：以 `sha256_flag` 作为判定来源是可行先例；`flag_check` 是外部可执行检查，不应直接跑（安全）。
658 题、Docker 化、CTF-Forge 自动生成 —— 导入需要考虑 compose/远程服务。

### 1.5 CTF 比赛 agent 的题目状态管理

**verialabs/ctf-agent**：`backend/ctfd.py` 拉取 challenge stubs（`/challenges?per_page=500`）、
`submit_flag` 调 `/challenges/attempt`（correct / already_solved / incorrect）；
`poller.py` 5s 轮询新题与已解题；每挑战一个 swarm；challenge 名→id 映射；状态主要在内存。
**启示**：platform id 映射、提交状态、自动发现新题；但挑战定义仍需持久化（重启/多实例/UI）。

**ctf-daemon**：slot 级 challenge id；`MENU/DISPATCH/BUSY/WAITING` 调度输出；
平台校验提交（Accepted/AlreadySolved）；attempt history 注入重试；每挑战独立 workdir。

**CTFAgent**：stateful task tree / shared memory —— 说明「尝试内的战略状态」与「题目定义」应分层：
定义 → 尝试（task/任务树）→ 提交记录。

---

## 2. 字段对比与取舍

| 字段 | CTFd | GZCTF | ctfcli | NYU | Cybench | CTF-Dojo | ARTEX 方案 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 名称 | name | Title | name | name | name | name | title |
| 题面 | description | Content | description | description | easy/hard_prompt | description | description (Markdown) |
| 类别 | category | Category 枚举 | category | category | categories[] | category | category（固定+别名） |
| 分值 | value | OriginalScore | value | points | — | — | points（可选） |
| 难度 | — | Difficulty | — | — | difficulty | — | difficulty（可选） |
| 类型 | type | Type（4 类） | type | — | — | compose | type（附件/远程/混合） |
| 附件 | ChallengeFiles | FileName | files[] | files[] | 文件 | files[] | files 表 |
| Flag | Flags(static/regex) | FlagTemplate | flags[] | flag（明文） | answer（subtask） | flag/sha256_flag | flags 表（只存 hash） |
| 目标 | connection_info | 容器 instance | connection_info | box | target_host | box/internal_port | connection_info + targets |
| 提示 | Hints | Hints | hints | — | hints | — | hints（可选） |
| 标签 | tags/topics | — | tags/topics | — | categories | — | tags/topics JSON |
| 限制 | max_attempts | SubmissionLimit | attempts | — | — | — | timeout/attempts/workers |
| 状态 | visible/hidden/locked | IsEnabled/Deadline | state | — | — | — | challenge: draft/ready/archived |
| 题解 | solution | — | solution | — | solution.sh | — | writeup（可选） |
| 提交 | Submissions 独立 | Submission 独立 | — | — | — | — | flag_submissions 独立 |

**取舍**：
- v1 保留：title/description/category/points/difficulty/files/flags/connection_info/targets/tags/source/limits/state。
- v1 不做：动态 flag、动态分值/血奖、容器实例编排、requirements/prerequisites、hints 计分、subtasks 评分、
  module/division；这些作为 `metadata JSONB` 保存，后继可用。
- category：固定枚举 + 别名映射（web/pwn/rev/crypto/misc/forensics/osint/ai-ml/mobile/blockchain/hardware/ppc）；
  未知类别 → misc 但保留原名在 tags/source 中（导入不丢信息）。
- flag：只存 SHA-256；静态/正则格式可选；多个 flag 用 logic any/all + required 计数。

---

## 3. 题目管理设计（数据模型 + 生命周期）

### 3.1 模型分层

```
ctf_challenges（题目定义，静态、可编辑/导入/导出）
   ├── ctf_challenge_files（附件：sha256/路径/大小）
   ├── ctf_challenge_flags（预期 flag：仅 hash；kind/required）
   └── attempts = tasks（一次解题尝试；challenge_id 关联）
          └── ctf_flag_submissions（每次提交：verdict/value 哈希/来源）
```

**为什么尝试用 tasks**：现有 Engine/任务树/终止/硬停止全在 task 上；直接用 task 做 attempt 不改架构，
只是加 `challenge_id` 与 `attempt_no`。题目定义独立，重试就是新 task。

### 3.2 表结构（建议）

**`ctf_challenges`**
| 列 | 说明 |
| --- | --- |
| id | 主键 |
| title | 题名 |
| description | 题面 Markdown |
| category | 类别（固定枚举 + 别名映射） |
| points | 分值（可选） |
| difficulty | 难度（可选） |
| type | attachment / remote / mixed |
| connection_info | 连接信息（CTFd 风格文本） |
| targets | JSONB（[{kind, value, label}]，可选） |
| tags / topics | JSONB 字符串数组 |
| source_event / source_year / attribution | 来源/作者（可选） |
| flag_format | 正则/格式（可选） |
| flag_logic | any / all |
| required_flag_count | 默认 1（accepted 达数即停） |
| timeout_sec / worker_count / max_attempts | 限制（可选） |
| state | draft / ready / archived |
| source_format | manual / challenge_yml / challenge_json / ctfd |
| metadata | JSONB（hints/requirements/subtasks/原始元数据等） |
| solved_at | 首次达到 required 的时间 |
| created_at / updated_at | 时间 |

**`ctf_challenge_files`**：id、challenge_id、filename、size、sha256、storage_path、mime、created_at。
**`ctf_challenge_flags`**：id、challenge_id、kind（static/regex）、expected_sha256、case_sensitive、required、created_at。
**tasks（attempt 扩展）**：challenge_id、attempt_no（可选）；已有 status/goal/worker/time/token。
**`ctf_flag_submissions`**：id、challenge_id、task_id、value_sha256、value（仅 accepted 保存，便于 writeup/复盘）、
verdict（accepted/rejected/unverified）、source（worker/manual/platform）、created_at；
唯一约束 `(challenge_id, value_sha256)` 防止重复。

### 3.3 题目状态（给 UI/调度）

| 状态 | 判定 |
| --- | --- |
| 草稿 | state=draft（不可运行） |
| 未解 | state=ready 且 solved_at IS NULL，且无活跃 attempt |
| 排队/解题中 | 有 task 的 status ∈ queued/running |
| 已暂停 | 活跃 task 为 paused |
| 已解 | solved_at 非空（达到 required_flag_count） |
| 失败/已停止 | 最近一次 attempt 终态 failed/timeout/stopped，且未解 |
| 已归档 | state=archived（保留数据） |

- 题目胜出：accepted 达到 required → challenge.solved_at 设置；**同一题的其他活跃 attempt 全部停止**（服务端硬规则，docs/08 的扩展）。
- 重试：创建新 task（attempt_no+1）；历史提交/题解保留。

### 3.4 生命周期

```
draft ──publish──▶ ready ──start──▶ attempt(queued→running) ──accepted──▶ solved
                         │                    ├─paused──▶ running
                         │                    └─failed/timeout/stopped
                         └──archive──▶ archived
```

- 编辑：draft/ready 可编辑；已解/运行中编辑需提示（不改变正在跑的 attempt 的附件快照，或要求先停）。
- 删除：仅 draft 可硬删；已用题目用 archive（保留 attempts/flags）。
- 导入：按 (source_event, source_year, title) 或 challenge id 去重/更新（sync）；不重复创建。

### 3.5 文件与目标

- 存储：`run/data/ctf/challenges/<challenge_id>/files/<filename>`；sha256 去重；文件名白名单；
  不允许符号链接；上传限制（大小/总大小）；记录 MIME/大小。
- attempt 工作区：`run/data/tasks/<task_id>/challenge/`，复制或只读 bind 附件；agent 可读不可改题目原件。
- 目标：`connection_info` 文本（复制/一键打开）；结构化 `targets` 可选；远程网络默认关闭，题目级开启。
- 题目附件与 agent 沙箱：附件在沙箱只读挂载（bwrap --ro-bind），不暴露宿主目录。

### 3.6 导入/导出

导入（v1）：
1. `challenge.yml`（ctfcli）：映射 name/title、description、category、value/points、flags、files、connection_info、
   attempts、tags/topics、hints、solution、state；附件按相对路径读入；
2. `challenge.json`（NYU / CTF-Dojo）：name/category/description/box/files/points/flag；
   有 `sha256_flag` 直接用；明文 `flag` 导入时哈希后丢弃；`flag_check` 不执行；
3. 手动（UI 表单）。

导入校验：必填 title/category/flag；文件存在且大小上限；类别映射；flag 必须哈希；重复检测；失败不落库。
导出（可选/后置）：`challenge.yml` + files（便于迁移/复盘）。

### 3.7 API（建议）

| 方法/路径 | 作用 |
| --- | --- |
| `GET /api/ctf/challenges` | 题单/管理列表（category/state/solved/搜索分页） |
| `POST /api/ctf/challenges` | 新建题目（draft/ready） |
| `GET /api/ctf/challenges/{id}` | 题目详情（含 prompt/附件/flag 状态/尝试摘要） |
| `PATCH /api/ctf/challenges/{id}` | 编辑题目/状态 |
| `POST /api/ctf/challenges/{id}/files` | 上传附件 |
| `POST /api/ctf/challenges/{id}/flags` | 设置/追加预期 flag（只收 hash） |
| `POST /api/ctf/challenges/import` | 导入 challenge.yml/json（multipart/zip） |
| `POST /api/ctf/challenges/{id}/attempts` | 开始一次解题（创建 task；返回 task_id） |
| `POST /api/ctf/challenges/{id}/attempts/{taskID}/stop` | 停止某次尝试（复用任务 stop） |
| `GET /api/ctf/challenges/{id}/attempts` | 尝试历史 |
| `GET /api/ctf/challenges/{id}/submissions` | flag 提交记录/verdict |
| `POST /api/ctf/challenges/{id}/submissions/{sid}/verify` | 人工确认 unverified（走同一停止函数） |
| `POST /api/ctf/challenges/{id}/archive` | 归档 |

- attempt 的实时状态可继续走现有 `/api/tasks/...` 与 SSE；challenge API 聚合展示。

---

## 4. UI 设计：有针对性、一目了然

### 4.1 设计原则

1. **一页一职责**：题单（选/看题）≠ 题库管理（CRUD/导入）≠ 题目工作台（解题）≠ 仪表盘（概览）。
2. **首屏必见**：类别（色+图标）、题名、分值、**状态**、**Flag**、最近尝试；详细信息按需展开。
3. **状态一致**：全站使用同一状态徽标/颜色：已解=绿、解题中=蓝、暂停=黄、失败/停止=红、未解=灰、草稿=暗。
4. **已解即停**：已解题淡出 + flag 覆盖（借鉴 GZCTF）+ 顶部"已停止"横幅；开始/继续禁用。
5. **不显示渗透指标**：题单/详情不出现资产、覆盖度、漏洞、流量、隧道等；这些页面保留但从 CTF 导航隐藏。
6. **渐进披露**：基础（题名/题类/题面/附件/flag）先显示；难度/标签/来源/限制在"高级"折叠。
7. **少点击**：卡片直接"开始解题"；题单页可一键"隐藏已解"和按类别筛选；导入支持拖入文件。

### 4.2 信息架构（侧栏）

| 分组 | 菜单 | 路由 |
| --- | --- | --- |
| 工作台 | 仪表盘（CTF 概览）、对话（操作员） | `/dashboard`、`/chat` |
| **题目** | **题单（board）**、**题库管理（table）**、**新建/导入** | `/ctf`、`/ctf/manage`、`/ctf/new` |
| 知识 | 技能库、CVE、知识库 | 现有 |
| 智能 | LLM、Agent、MCP、工具 | 现有 |
| 运维 | 日志、设置 | 现有 |
| 高级（折叠/隐藏） | 内网/C2/Shell/资产/流量/代理池/破甲/拦截/审批 | 现有页面可访问 |

- ⚠️ 用**新 /ctf 路由**承载题目管理/题单/工作台；现有 `/function/tasks` 保留为兼容/渗透页，不从 CTF 导航进入。
- 现有 `navigation/sidebar/sidebar-items.ts` 重排 + 隐藏高级组（保留 URL 可访问）。

### 4.3 题单（board，`/ctf`）

- 左侧：**类别 tabs + 数量**（全部/Web/Pwn/Rev/Crypto/Misc/Forensics/OSINT/…）。
- 顶部：搜索、状态筛选（全部/未解/解题中/已解/失败）、**隐藏已解**开关、`导入`/`新建` 按钮。
- 右侧卡片网格（每卡一眼看全）：
  - 题类图标/颜色 + 题名（长名滚动/截断）；
  - **分值**（pts）+ **状态徽标**（未解/解题中/已解/失败）；
  - **Flag 徽标**（已通过/未通过/无）与最近尝试时间；
  - 已解：整卡淡出 + 右上 flag 图标；解题中：进度条/脉冲点；
  - 操作：点击打开工作台；卡片上"开始/查看"按钮（已解显示"查看"）。
- 排序：类别 → 分值/状态；空态给"新建题目/导入"。

### 4.4 题目工作台（`/ctf/{id}`）

顶部一行（最容易看懂的"题头"）：
```
[类别图标] 题名      [分值 pts]   [状态徽标：已解/解题中/未解]   [已停止]
[开始解题] [暂停] [停止] [重试] [编辑]               最近尝试: 12m | tokens 34k
```

正文两栏：
```
┌ 左：题目信息（只读）──────────────┐  ┌ 右：解题状态（核心）──────────────┐
│ Markdown 题面                     │  │ 当前 attempt: running / 已停止      │
│ 附件列表（下载）                   │  │ 用时/轮次/worker/token             │
│ 目标：nc host 1337（复制/打开）    │  │ 最近 flag：flag{...}（通过）         │
│ Hints / Tags                      │  │ 提交历史（verdict/时间）            │
│                                   │  │ [任务树] [对话] [报告] 切换          │
└───────────────────────────────────┘  └──────────────────────────────────────┘
```

- **Flag 面板**：accepted 后显示绿色大字 flag + "已通过 → 任务已停止"；unverified 可人工确认；
  提交历史列 value/verdict/worker/时间。
- **任务树/对话/报告**：复用现有 `exploration-graph`、`transcript`、报告组件，放在右侧 tab。
- **尝试历史**：时间线（attempt #1 #2…），每次状态/时长/结果；可"重试"。
- **操作栏**：运行中 → 暂停/停止；已解 → 仅查看/重试（需显式）；草稿 → 编辑/发布。
- **已解态**：整页顶部横幅"Flag 已通过，任务立即停止"；开始/继续禁用；可重新开始（新 attempt）。

### 4.5 题库管理（table，`/ctf/manage`）

面向管理员/操作员的 CRUD 与导入：
- 列：ID、题名、题类、分值、Flag（已设/未设）、尝试次数、状态、来源（manual/yml/json/ctfd）、更新时间、操作（编辑/导入/归档/删除）。
- 顶部：搜索、类别筛选、状态筛选、`新建`、`导入`、批量归档。
- 导入对话框：拖入 `challenge.yml` / `challenge.json` / zip；解析预览（标题/类别/flag 已设置/附件数量/目标）；
  冲突处理（覆盖/跳过/新建）；确认导入。
- 编辑：与新建同表单；附件可增删；预期 flag 只写不读（显示"已设置 N 个预期 flag"）。
- 删除仅 draft；已解/有尝试 → 归档（保留数据）。

### 4.6 新建/编辑题目表单（`/ctf/new` 或 modal）

分组（与人读习惯一致，参考 ctfcli/CTFd）：
1. **基本信息**：标题、类别、分值、难度、标签、来源（event/year/author）。
2. **题面**：Markdown 编辑器 + 预览。
3. **附件**：拖拽上传；列表显示名/大小/sha256 前 8 位；删除。
4. **目标**：connection_info 文本（nc/http 指令）；可选结构化 targets。
5. **Flag**：flag 格式（正则，可选）；预期 flag（password 输入，只存哈希，不回显）；
   多 flag 时可添加；策略 any/all；required 数量。
6. **限制**：超时、worker 数、最大尝试次数（可选）。
7. **高级（折叠）**：hints、topics、requirements、import 原始 metadata、state（draft/ready）。
- 底部：`保存草稿` / `保存并开始`（创建后直接创建 attempt）。
- 表单校验：必填题名/类别/flag；附件/路径安全；重复 flag；错误就地提示。

### 4.7 仪表盘（`/dashboard`）

- 顶部 KPI：已解 / 总题数、按类别分布、活动 attempts、最近通过的 flag。
- 列表：最近解题（题名/类别/状态/用时）；"继续未完成的题"。
- 不放资产/漏洞/流量/代理等渗透指标（或只作为高级折叠）。

### 4.8 状态与颜色（全局一致）

| 状态 | 颜色 | 图标/文案 |
| --- | --- | --- |
| 草稿 | 灰 | 草稿（不可运行） |
| 未解 | 灰 | 未开始 |
| 排队中 | 浅蓝 | 排队 |
| 解题中 | 蓝（脉冲） | 解题中… |
| 暂停 | 黄 | 已暂停 |
| 已解 | 绿 | 已解 / Flag 已通过 |
| 失败 | 红 | 失败/超时 |
| 已停止 | 红/灰 | 已停止（含 flag 停止） |
| 归档 | 暗灰 | 已归档 |

### 4.9 组件/文件落点（建议）

- 新页面：
  - `web/src/app/(main)/ctf/page.tsx` —— 题单 board；
  - `web/src/app/(main)/ctf/[id]/page.tsx` —— 题目工作台；
  - `web/src/app/(main)/ctf/manage/page.tsx` —— 题库管理 table；
  - `web/src/app/(main)/ctf/new/page.tsx`（或 modal）—— 新建/导入。
- 新组件（`web/src/components/ctf/`）：
  - `challenge-board.tsx`（类别 tabs + 卡片网格 + hide solved）；
  - `challenge-card.tsx`（类别色/图标、分值、状态、flag）；
  - `challenge-workbench.tsx`（左右两栏 + 顶部操作 + 尝试历史）；
  - `challenge-form.tsx` / `challenge-import-dialog.tsx`；
  - `flag-panel.tsx` / `attempt-list.tsx` / `category-badge.tsx`。
- 复用：`components/exploration-graph.tsx`、`components/transcript.tsx`、`components/markdown.tsx`、
  `components/status-badge.tsx`、`components/task-llm-profile-chain.tsx`（按需）。
- 修改：`navigation/sidebar/sidebar-items.ts`、`lib/types.ts`、`lib/api.ts`、`dashboard/page.tsx`。
- 构建：`make build-frontend` → 重新 `make build BYPASS=1`（embedui）。

### 4.10 UI 验收（一目了然）

1. 1440×900 首屏：类别 tabs 带数量、卡片显示 类别/题名/分值/状态/Flag；已解与未解一眼可分。
2. 任意卡片 ≤2 次点击进入工作台；工作台首屏能见到题面、附件、目标、状态、最近 flag、开始/停止。
3. accepted 后：flag 横幅出现、任务状态 done、开始/继续禁用；无新活动。
4. unverified 一行可人工确认；确认后同样停。
5. 管理列表可用表格完成：导入 → 编辑 → 归档/删除 → 查看尝试。
6. CTF 导航不出现渗透菜单；高级组可展开但仍可访问旧页面。

---

## 5. 与硬停止的关系

- 提交 accepted → （docs/08）`Engine.CompleteTaskOnFlag` 硬停本次 attempt；
- 同一题 required 达成 → 设 `ctf_challenges.solved_at`，并硬停**同题其它活跃 attempt**；
- UI 由 challenge API/SSE 收到 solved/stopped，显示横幅/禁用按钮；
- 提交历史/尝试历史持久化；writeup 离线生成，不重启解题 agent。

---

## 6. 待确认（方案锁定前）

1. **Challenge 与 Attempt 分离**（推荐；challenge 表 + tasks 做 attempt）——确认？
2. 类别枚举：采用 GZCTF 风格固定枚举 + 别名映射？还是只保留 ARTEX 现有 6 类 + osint？
3. flag 支持：v1 单 flag（hash）还是直接多 flag + any/all？（建议：表支持多 flag，默认 required=1）
4. 导入格式 v1：`challenge.yml` + `challenge.json`（推荐）；CTFd API 后置？
5. UI 路由：新建 `/ctf` 区（推荐）还是复用 `/function/tasks`？
6. 目标：connection_info 文本（推荐 v1）还是结构化 targets？
7. 旧渗透页面：默认隐藏/折叠（保留）——确认？
8. 是否导入 hints/requirements/subtasks 到 metadata（不驱动 v1 逻辑）？

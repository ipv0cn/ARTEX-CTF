# 前端 UI 改造确定版（v1.0）

> 状态：**确定版**（不再留选项；按本文实现）。
> 关联：docs/07（CTF 解题架构）、docs/08（flag 通过即停硬规范）、docs/09（题目管理调研 + 数据模型）。
> 前提：**Challenge（题目）与 Attempt（尝试=task）分离；flag accepted → 硬停止**。

---

## 0. 决策摘要

1. **新建 CTF 区 /ctf**：题单（board）、题目工作台、题库管理、新建/编辑；不与渗透任务页混用。
2. **导航**只保留 CTF 工作台、题目、知识、智能、运维；渗透页面保留但默认隐藏（高级入口/URL 可访问）。
3. **题单**：类别 tabs + 数量 + 隐藏已解 + 卡片（类别图标/色、题名、分值、状态、Flag）。
4. **题目工作台**：顶部题头 + 操作；左题面/附件/目标；右状态/Flag/提交历史/**任务树/对话/报告**；
   已解后 "Flag 已通过，任务已停止" + 禁用开始/继续。
5. **题库管理**：表格 CRUD/导入/归档；导入 challenge.yml/challenge.json；flag 只存哈希。
6. **任务下发**：题单/管理页"开始解题" → 创建 Attempt（task）→ 工作台；一次题目只允许一个活跃 Attempt；
   支持暂停/继续/停止/重试；停止与 flag 停止都是服务端终态。
7. **数据**：Challenge/Attempt/Submission 由后端 API 提供；attempt 的实时状态复用 task API/活动轮询。

---

## 1. 新的任务下发流程（UI 契约）

### 1.1 主流程

```
[题单/管理页] 点击「开始解题」
        │ POST /api/ctf/challenges/{id}/attempts
        ▼
服务端校验：state=ready、无活跃 attempt、未归档
        │
        ├─ 已有活跃 attempt → 409 {active_task_id, status} → UI 跳到该 attempt
        │
        ▼
创建 task：challenge_id / attempt_no / name=题名 / goal=提交本题 flag
（worker_count/timeout/LLM 链取 challenge 配置）
        │
        ▼
返回 {task_id, attempt_no, status:"queued"}
        │
        ▼ UI 跳转 /ctf/challenges/{id}?attempt={task_id}
Engine：planner/worker + 探索图（任务树）
        │
        ├─ 运行中：轮询 task + 活动（任务树/对话）；SSE（sessions 事件）如可用
        ├─ 暂停/继续：POST /api/tasks/{id}/control {action: pause|resume}
        ├─ 停止：POST /api/tasks/{id}/control {action: stop}（新动作；任务 failed + terminal_reason=user_stop，UI 显示已停止）
        │
        ▼ worker submit_flag → 服务端 accepted
Engine.CompleteTaskOnFlag(task)
   → task status = done（硬停：planner/worker 全部退出）
   → 达到 required_flag_count：challenge.solved_at 设置
   → 同题其它活跃 attempt 全部停止
        ▼
UI：Flag 横幅「已通过」+「任务已停止」；开始/继续禁用
```

### 1.2 规则

- **一题一个活跃 attempt**：新请求遇到活跃 attempt 直接返回它，不创建第二个。
- **开始**：仅 state=ready 且未解、无活跃 attempt。
- **已解**：不显示开始；"重新尝试（调试）"只在更多菜单中，需确认；不改变已解状态。
- **停止**：新 task 控制动作 `stop` → 任务 `failed` + `terminal_reason=user_stop`（不删除数据、可重试；UI 显示“已停止”）。
- **重试**：终态失败/超时/停止后 → 新 attempt（attempt_no+1），历史保留。
- **暂停/继续**：沿用现有 task control。
- **多 flag**：工作台显示"已获取 k / required"；达到 required 才判定已解并停止。
- **全部只由服务端判定**：UI 不做 accepted 判定；只展示 API 结果。

### 1.3 任务/尝试状态映射（全站一致）

| task.status | 工作台/题单显示 |
| --- | --- |
| created / queued | 排队中 |
| running | 解题中… |
| paused | 已暂停 |
| done（flag accepted） | 已解 / 已停止（flag 停止；terminal_reason=flag_accepted） |
| failed | 失败 |
| timeout | 超时 |
| failed + terminal_reason=user_stop | 已停止 |
| （无 attempt） | 未解 |

题单的"已解"以 `challenge.solved_at` 为准；有活跃/最近 attempt 时显示对应状态。
"失败/超时/已停止"是**未解**的尝试终态，可重试。

---

## 2. 路由与导航

### 2.1 新路由（Next App Router）

| 路由 | 页面 | 说明 |
| --- | --- | --- |
| `/ctf` | 题单 board | 选/看/开始 |
| `/ctf/challenges/[id]` | 题目工作台 | 解题 + flag + 尝试历史；`?attempt=taskID` 指定尝试 |
| `/ctf/manage` | 题库管理 | 表格、导入、编辑、归档 |
| `/ctf/new` | 新建题目 |
| `/ctf/challenges/[id]/edit` | 编辑题目 | 同表单 |
| `/dashboard` | CTF 概览 | 替换原渗透仪表盘 |
| `/chat` | 对话 | 默认题目卡片网格；点卡片 → `?ctfChallenge=<id>` 只显示该题 attempt/专家会话；`?ctfTask=<id>` 直达对应 attempt；`?chats=1` 保留旧普通对话列表；不显示全局 Agent 分组 |

旧路由（`/function/tasks`、`/intranet`、`/c2`、`/webshell`、`/function/assets`、
`/function/findings`、`/function/traffic`、`/function/commands`、`/proxy-pool`、`/armor`、
`/system/intercept` 等）**保留且 URL 可访问**，从 CTF 侧栏隐藏。

### 2.2 侧栏

| 分组 | 菜单 |
| --- | --- |
| 工作台 | 仪表盘（CTF 概览）、对话 |
| **题目** | **题单**、**题库管理**、新建题目 |
| 知识 | 技能库、CVE、知识库 |
| 智能 | LLM、Agent、MCP、工具 |
| 运维 | 日志、系统配置 |
| 高级（折叠，默认收起） | 内网 / C2 / Shell / 资产 / 流量 / 代理池 / 破甲 / 拦截 / 审批 |

- `navigation/sidebar/sidebar-items.ts` 重排；高级分组默认折叠（可展开），页面不删。

---

## 3. 页面规格

### 3.1 题单 `/ctf`

顶部：
```
[题单]                     [导入] [新建题目]
[搜索 题名/标签] [状态▾: 全部/未解/解题中/已解/失败] [隐藏已解 ○]
```

主体：左侧 **类别 tabs + 数量**（全部 / Web / Pwn / Rev / Crypto / Misc / Forensics / OSINT / AI / Mobile / Blockchain / …），
右侧卡片网格。

卡片（一眼看全）：
- 类别色条 + 图标；
- 题名（长名截断/悬浮）；
- **分值**（`pts`）；
- **状态徽标**：未解/排队/解题中/已暂停/已解/失败/超时/已停止；
- **Flag 徽标**：已通过（绿）/未解（灰）/部分（多 flag）；
- 最近尝试时间、尝试次数（小字）；
- 主操作：未解→"开始解题"；运行→"查看"；已解→"查看"。

状态表现：
- **已解**：卡片淡出 + 右上 flag 图标（借鉴 GZCTF）；
- **解题中**：蓝色脉冲点/进度条；
- **失败/停止**：红色徽标；
- 隐藏已解开关（默认关）；空态给"新建/导入"。

交互：点击卡片 → 工作台；卡片"开始解题" → 1.1 流程；卡片"查看" → 工作台。
排序：默认类别顺序，再按分值降序；支持分值/状态切换。
数据：`GET /api/ctf/challenges?category=&status=&q=`。

### 3.2 题目工作台 `/ctf/challenges/[id]`

**题头（固定）**：
```
[类别图标] 题名    [100 pts]   [状态徽标]   [Flag 已通过/部分/未解]
[开始解题 | 暂停 | 继续 | 停止 | 重试]   [编辑]      用时 12m · 34k tokens
```

**两栏**（≥1280px；小屏上下堆叠）：
- **左：题目信息（只读）**
  - Markdown 题面（渲染/代码高亮）；
  - 附件列表：文件名 / 大小 / 下载；
  - 目标：connection_info 文本 + 复制/打开按钮；
  - Hints、Tags、来源（event/year/author）。
- **右：解题状态**
  - 当前 attempt 卡：编号、状态、worker 数、用时、token、当前模型；
  - **Flag 面板**：已获得 flag（accepted，大号绿色）、提交历史（value/verdict/worker/时间）；
    unverified 行的"人工确认"；多 flag 的 k/required；
  - **操作员输入**："给 Agent 留言"（发送到当前 attempt；复用任务消息/steer）；
  - Tabs：**任务树**（exploration graph）/ **对话**（worker/planner transcript）/ **报告**（writeup）。
- **尝试历史**（右侧底部/抽屉）：attempt #、状态、时长、token、结果；可切换查看；"重试"。

**状态行为**：
- 未解：主按钮"开始解题"；无 attempt 时右侧显示"尚未开始"+开始。
- 运行：显示暂停/停止；轮询 task + activity（3–5s）。
- 暂停：显示继续/停止。
- 已解：顶部横幅 **"Flag 已通过，任务立即停止"**；开始/继续禁用；显示 accepted flag。
- 失败/超时/停止：显示重试；无自动重跑。
- 草稿：显示编辑/发布；不可开始。
- 归档：只读。

**Flag 面板（重点）**：
- 成功：`flag{...}` 大字 + "accepted" + "任务已停止"；
- 未解：提交记录列表 + 最近 verdict；
- unverified：黄色行 + "人工确认"按钮（调用 verify 端点，走同一硬停止）；
- 不显示预期 flag（只显示"已设置 N 个预期 flag"）。

**任务树/对话/报告**：复用现有 `exploration-graph.tsx`、`transcript.tsx`、报告组件；
不显示资产/覆盖度/拦截/复测/会话 tab（远程题需要会话时可另行入口）。


> 2026-12-31 调整：工作台改为「宽主栏 + 窄侧栏」——左侧宽栏为 题目信息 + 任务树/对话/报告 Tabs；右侧窄栏为 当前尝试/留言 → Flag → 尝试历史。Tabs 固定 520px 内滚，留言框固定 96px 内滚。

### 3.3 题库管理 `/ctf/manage`

表格列：**ID / 题名 / 题类 / 分值 / Flag / 尝试次数 / 状态 / 来源 / 更新时间 / 操作**。
- 顶部：搜索、类别/状态筛选、`导入`、`新建`、批量归档；
- 操作：编辑、开始解题、归档、删除（仅 draft）；
- 导入对话框：拖入 `challenge.yml` / `challenge.json` / zip → 解析预览
  （题名/题类/flag 已设置/附件数/目标）→ 冲突处理（新建/覆盖/跳过）→ 确认；
- 状态徽标与题单一致；行内可展开看最近 attempt。

### 3.4 新建/编辑题目 `/ctf/new`、`/ctf/challenges/[id]/edit`

分区（由浅入深）：
1. **基本信息**：题名、类别、分值、难度、标签、来源（event/year/author）。
2. **题面**：Markdown 编辑器 + 预览。
3. **附件**：拖拽上传；列表（名/大小/sha256 前 8 位）；删除。
4. **目标**：connection_info 文本（nc/http 指令）；可选结构化 target。
5. **Flag**：flag 格式（正则，可选）；预期 flag（password，只存哈希，不回显）；
   多 flag（any/all；required 数量）。
6. **限制**：超时、worker 数、最大尝试次数。
7. **高级（折叠）**：hints、topics、requirements、metadata、state（draft/ready）。

底部：`保存草稿` / `保存并开始`（保存为 ready + 创建 attempt）。
校验：必填题名/类别；**预期 flag 可选**（留空：比赛/未知 flag → 提交候选 flag 后人工确认；已知答案才填写）；类别映射；文件大小；重复 flag；错误就地提示。

### 3.5 仪表盘 `/dashboard`

- KPI：已解 / 总题数、解题中、未解、最近通过的 flag；
- 类别分布（柱/饼）；
- 最近活动：最近解题、最近尝试；
- 保留系统资源卡；
- 不显示资产/漏洞/流量/代理等渗透指标。

### 3.6 对话 `/chat` 与系统页

- 对话保留（操作员/mainagent）；工作台可跳转；不替代工作台。
- 系统：LLM、Agent、MCP、工具、技能、CVE、日志、设置保留；
  技能库默认显示 CTF 技能；Agent/prompt 保留可编辑。

---

## 4. 组件与数据层

### 4.1 类型（`web/src/lib/types.ts`）

```ts
type CtfChallengeStatus = "draft"|"unsolved"|"queued"|"running"|"paused"|"solved"|"failed"|"timeout"|"stopped"|"archived";
interface CtfChallenge {
  id: number; title: string; description: string; category: string; points?: number;
  difficulty?: string; type: "attachment"|"remote"|"mixed";
  connection_info?: string; files?: CtfFile[];
  flag_status?: "none"|"partial"|"solved"; required_flags?: number; got_flags?: number;
  status: CtfChallengeStatus; active_task_id?: string; attempts_count?: number;
  solved_at?: string; updated_at?: string;
}
interface CtfAttemptSummary { task_id: string; attempt_no: number; status: TaskStatus; started_at?: string; completed_at?: string; tokens?: number; }
interface CtfFlagSubmission { id: number; value?: string; value_sha256: string; verdict: "accepted"|"rejected"|"unverified"; source: string; task_id?: string; created_at: string; }
```

- `TaskStatus` 保持现有枚举；任务 DTO 增加 `terminal_reason`；UI 以 `failed + terminal_reason=user_stop` 派生“已停止”。

### 4.2 API 客户端（`web/src/lib/api.ts`）

- `ctfChallenges(params)`、`ctfChallenge(id)`、`ctfCreate(input)`、`ctfUpdate(id,input)`；
- `ctfImport(formData)`、`ctfUploadFile(id, file)`；
- `ctfAttempts(id)`、`ctfStartAttempt(id)`、`ctfStopAttempt(id, taskId)`；
- `ctfSubmissions(id)`、`ctfVerifySubmission(id, sid)`；
- `ctfArchive(id)`；
- 现有 `controlTask(taskId, "pause"|"resume")` 复用；新增 `stopTask(taskId)`（POST /api/tasks/{id}/control {action:"stop"}）。

### 4.3 新组件（`web/src/components/ctf/`）

| 组件 | 职责 |
| --- | --- |
| `challenge-board.tsx` | 类别 tabs、隐藏已解、卡片网格、筛选 |
| `challenge-card.tsx` | 类别色/图标、题名、分值、状态、flag、主操作 |
| `challenge-workbench.tsx` | 题头 + 两栏 + 操作 + 尝试历史 |
| `challenge-form.tsx` | 新建/编辑（分区表单） |
| `challenge-import-dialog.tsx` | 导入预览/冲突/确认 |
| `flag-panel.tsx` | accepted flag、提交历史、人工确认 |
| `attempt-list.tsx` | 尝试历史时间线 |
| `category-badge.tsx` | 类别色/图标/文字 |
| `ctf-status-badge.tsx` | 统一状态徽标 |

复用：`components/exploration-graph.tsx`、`components/transcript.tsx`、`components/markdown.tsx`、
`components/status-badge.tsx`、`components/task-llm-profile-chain.tsx`（按需）。

### 4.4 数据刷新

- 题单/管理：页面聚焦 + 操作后刷新；有活跃 attempt 时 5s 轮询 `/api/ctf/challenges`。
- 工作台：运行中 3–5s 轮询 `/api/tasks/{id}` + `/api/ctf/challenges/{id}`（含 submissions）；
  活动/任务树/对话用现有 activity 轮询或 sessions SSE；终态后停轮询。
- 操作成功后立即刷新并更新按钮；失败显示服务端错误。

---

## 5. 颜色 / 图标 / 状态

| 状态 | 颜色 | 文案 |
| --- | --- | --- |
| 草稿 | 灰 | 草稿 |
| 未解 | 灰 | 未解 |
| 排队 | 浅蓝 | 排队中 |
| 解题中 | 蓝（脉冲） | 解题中… |
| 暂停 | 黄 | 已暂停 |
| 已解 | 绿 | 已解 / Flag 已通过 |
| 失败 | 红 | 失败 |
| 超时 | 红 | 超时 |
| 已停止 | 红/灰 | 已停止 |
| 归档 | 暗灰 | 已归档 |

类别颜色/图标（固定）：
web=蓝、pwn=红、rev=紫、crypto=琥珀、misc=青、forensics=青绿、osint=绿、ai=粉、mobile=橙、
blockchain=金、hardware=灰蓝、ppc=浅紫；未知=misc。

---

## 6. 实施顺序（与后端并行）

1. **后端先行**：challenge/files/flags/submissions/attempt API；task stop 终态；challenge_id 关联。
2. 前端类型/API 客户端 + 新路由骨架 + 侧栏。
3. 题单 board + 卡片 + 开始/查看；隐藏已解。
4. 工作台 + Flag 面板 + 状态/轮询 + 尝试历史；复用任务树/transcript/报告。
5. 题库管理 table + 新建/编辑表单 + 导入对话框。
6. 仪表盘 CTF 概览 + 隐藏旧导航；清理旧任务详情入口（保留 URL）。
7. 验收：mock LLM/真实题各跑通；浏览器回归。

---

## 7. 验收

1. 题单首屏：类别 tabs 数量、卡片（类别/题名/分值/状态/Flag）齐全，已解淡出+flag；
2. 开始解题：创建 attempt 并跳工作台；重复点击命中已有活跃 attempt（不创建第二个）；
3. 运行/暂停/继续/停止/重试 状态正确，刷新页面不丢；
4. Flag accepted：工作台立刻显示"Flag 已通过，任务已停止"、按钮禁用、无新活动；
5. unverified 人工确认后同样停止；多 flag 达到 required 才已解；
6. 管理页：导入 challenge.yml/json → 预览 → 冲突处理；编辑（flag 不回显）→ 归档/删除；
7. 旧渗透页面从导航隐藏但 URL 仍可访问；CTF 页面不出现渗透指标；
8. 前端构建（`make build-frontend`）+ Go 构建通过，现有单元测试不回归。

---

## 8. 与后端契约的硬约束（实现前确认）

- `POST /api/ctf/challenges/{id}/attempts` 返回 `{task_id, attempt_no, status}`；活跃 attempt 冲突返回 409 带 `active_task_id`；
- `POST /api/tasks/{id}/control` 新增 `action:"stop"`：任务落 `failed` + `terminal_reason=user_stop`（UI 显示已停止）；
- `GET /api/ctf/challenges/{id}` 必须包含：status、active_task_id、flag_status、got_flags/required_flags、solved_at、attempts_summary；
- `GET /api/ctf/challenges/{id}/submissions` 返回 verdict/value（accepted 可显示）/time；
- flag 校验一律服务端；UI 不显示预期 flag；accepted 后不再有新 planner/worker。

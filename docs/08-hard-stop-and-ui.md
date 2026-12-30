# 硬规范：Flag 通过即停 + 前端 UI 方案（v0.1）

> 目标：专精于 CTF 解题的 Agent（docs/07 v0.3）。
> **题目管理与 UI 深化：见 docs/09-challenge-management.md（本文 Part B 为初版）。**
> **UI 最终确定版：见 docs/10-ui-redesign.md。**
> 本文两部分：A. flag accepted → 任务立即停止（代码强制）；B. 前端 UI 改造方案。
> 原则：保留 ARTEX 架构与 Agent 设计（ADR 0002）；不靠提示词做硬约束。

---

# Part A：Flag 通过 → 任务立即停止（硬规范）

## A1. 规则

1. **服务端判定 accepted 的瞬间**，任务进入终态（`done`），**不允许**再出现：
   - 任何新的 planner round；
   - 任何 worker 领取新 intent；
   - 任何新的解题工具调用 / LLM 解题调用。
2. 判定必须在**服务端**（本地 SHA-256 / 平台 API）；模型说"我拿到 flag"不算。
3. **只有 accepted 触发**；`rejected` / `unverified` 不触发。
   `unverified`（无预期哈希、只过格式）由操作员在 UI 确认后走**同一个**停止函数。
4. **默认第一个 accepted 即停**（单 flag 场景）；多 flag 题目用 `required_flag_count`（默认 1）控制，
   达到数量才停。
5. 所有来源统一：worker 的 `submit_flag`、mainagent 工具、操作员确认 API、平台回调 —— 全部调用
   `Engine.CompleteTaskOnFlag`。
6. 停后 writeup 是**离线后处理**（从 facts/flags/trace 生成），不再启动 agent 解题，也不再消耗解题轮次。

## A2. 调用链（代码强制）

```
submit_flag(value, evidence)  [worker/planner/mainagent]
   │
   ▼
server 端校验（FlagStore.Submit）：
   normalize → sha256 → 查 expected hashes → verdict
   │  accepted
   ▼
持久化：flag 记录 + accepted 计数
   │
   ▼
agent.FlagAcceptedHook(taskID, flagID)     ← server 启动时接线
   │
   ▼
Engine.CompleteTaskOnFlag(taskID, flagID)：
   1. CAS  tasks.status → 'done'（SetTaskStatusGuarded；已终态则 no-op）
   2. cancelExec(taskID, AbortFlagAccepted)   // 取消 planner.Plan / worker.Execute
   3. (可选) 取消 task runtime ctx             // 让 planner/worker 常驻循环退出
   4. emit activity/SSE（flag accepted，任务停止）
   5. 返回
   │
   ▼
工具返回 accepted；worker 的 ctx 已取消 → 本轮立即结束
```

### 为什么不能只靠提示词

- 模型在提交后可能继续尝试别的思路（或同一轮继续调用工具）。
- 提示词只能"劝"；硬规范必须由 **status 门 + context cancel** 强制。
- 现有 `prove_goal → planner 判 met → done` 路径依赖 planner 下一轮，**不够即时**；
  `submit_flag` accepted 必须**同步**触发终止，不等待 planner。
- 现有 `runRound` 和 `workerLoop` 都会检查 `isTerminalStatus(task)`（status=done 后不再规划/领取）；
  `cancelExec` 取消正在跑的 `planner.Plan` / `worker.Execute`；
  现有 `runIntent` 的「任务已终态」分支会把 running intent 标 `stopped`（不是 blocked）。
  **这些现有机制就是硬门禁，只需新增 accepted → CompleteTaskOnFlag 的入口。**

## A3. 关键实现点

| 文件 | 改动 |
| --- | --- |
| `agent/cancelcause.go` | 新增 `AbortFlagAccepted`（code `flag_accepted`）；不加入 taskExecutionPaused（它不是暂停，不会退回 open） |
| 新 `db/ctf.go` | flag 提交/校验/计数；`required_flag_count`；accepted 集合；提交去重 |
| 新 `agent/ctf_tools.go` | `submit_flag` / `flag_status`；accepted 时调用 `FlagAcceptedHook` |
| 新 `server/ctf_flags.go` | 接线：校验 + hook → `Engine.CompleteTaskOnFlag`；人工确认端点 |
| `server/engine.go` | 新增 `CompleteTaskOnFlag`（CAS + cancelExec + 可选 runtime cancel + activity） |
| `server/manager.go` | 确认 `SetTaskStatusGuarded` 的 CAS 语义可复用（现有） |
| 测试 | 见 A5 |

### Completion 伪代码

```go
func (e *Engine) CompleteTaskOnFlag(taskID string, flagID int64) bool {
    // 1) 先落终态：之后 runIntent 的终态分支才能正确把 running 标 stopped
    won, err := e.m.SetTaskStatusGuarded(taskID, "done")
    if err != nil || !won {
        return false // 已终态 / 竞争失败 → 幂等 no-op
    }
    // 2) 取消任务执行上下文：planner.Plan / worker.Execute 立刻返回
    e.cancelExec(taskID, agent.AbortFlagAccepted)
    // 3) 可选：取消 task runtime，让 planner/worker 常驻循环退出
    if rt := e.runtimeFor(taskID); rt != nil {
        rt.cancel()
    }
    // 4) 广播 + 记录
    e.emitActivity(..., db.Activity{Worker: "system", Kind: "text",
        Summary: "flag 已通过校验，任务立即停止"})
    return true
}
```

> 顺序很重要：**先 CAS done，再 cancel**；否则 `runIntent` 可能把被取消的 worker 当成 paused/重试。

### 并发与幂等

- **CAS 先赢**：多个 worker 同时提交 accepted 时，只有第一个能把 status 从 running → done；
  第二个返回 false，不再取消/广播。
- **重复提交**：`UNIQUE(task_id, value_sha256)` 去重；同一值不重复触发。
- **终态后工具调用**：ctx 已取消 + 终态门；即便有极短的竞态写入，任务结果以 done 为准，
  不再产生新的规划/领取。
- **多个任务**：只停 `taskID` 对应的任务，不影响同批次其它题目。

## A4. 边界情况

- **unverified**：不停止；记录提交（待人工确认）。人工确认 accepted 时走同一 `CompleteTaskOnFlag`。
- **rejected**：不停止；worker 继续。
- **多 flag**：accepted 计数达到 `required_flag_count` 才停；默认 1（"得到 flag 就停"）。
- **平台 API**：平台返回 Accepted/AlreadySolved → 视为 accepted → 同一停止函数。
- **手动停止**：现有 Stop/Pause 路径不变；flag 停止是独立的终态路径。
- **writeup**：停后由后台任务从 facts/flags/trace 生成；如需 LLM 生成，也是独立于解题的
  post-process，不再走 planner/worker 循环。

## A5. 验收（必须测）

1. accepted → 任务在极短时间内变为 `done`；task ctx 被取消；running intent → `stopped`。
2. 提交 accepted 后**不再出现**新的 planner round / 新 intent / 新 LLM 调用（用 mock LLM 计数断言）。
3. 两个 worker 并发 accepted → 只触发一次终止（CAS）。
4. `unverified` / `rejected` → 任务继续，不停止。
5. 多 flag：`required_flag_count=2` 时，第一个 accepted 不停，第二个才停。
6. 平台回调/人工确认 accepted → 与 worker 提交走同一停止路径。

---

# Part B：前端 UI 改造方案

## B1. 定位

UI 从"渗透作战台"改成 **CTF 解题工作台**：
- 核心视图：**题单 → 题目 → 解题过程（任务树/对话）→ flag → writeup**；
- **保留** ARTEX 的 UI 框架、任务详情/图谱/transcript/SSE 等组件；
- 渗透相关页面**保留但默认隐藏/折叠**（ADR 0002，不删页面）。

## B2. 侧栏信息架构

| 分组 | 菜单 | 页 |
| --- | --- | --- |
| 工作台 | 仪表盘（CTF 概览）、对话 | `/dashboard`、`/chat` |
| 题目 | 题单（挑战列表）、新建题目 | `/function/tasks`（改 label） |
| 知识 | 技能库、CVE、知识库 | 现有页面 |
| 智能 | LLM、Agent、MCP、工具 | 现有页面 |
| 运维 | 日志、设置 | 现有页面 |
| 高级（折叠，默认隐藏） | 内网/C2/Shell/资产/流量/代理池/破甲/拦截/审批 | 现有页面，按 URL 仍可访问 |

- 现有 `navigation/sidebar/sidebar-items.ts` 增删/分组；隐藏项通过配置或 hidden 分组实现。
- 不删页面（保留架构）。

## B3. 页面改造

### 3.1 题单（复用 `function/tasks/page.tsx`）

- 列：题目名、**题类**（web/pwn/rev/crypto/misc/forensics/osint）、**分值**、状态、
  **Flag**（未提交/已通过/被拒）、**用时**、并发/状态、操作（开始/停止/查看）。
- 筛选：题类、状态、是否已解。
- 新建题目弹窗：
  - 标题 / 题面（Markdown）/ 题类 / 分值；
  - **flag 规则**：格式正则 + 预期 flag（password 输入，**只存哈希，不回显**）；
  - 远程 target（可选）；
  - **附件上传**（多文件）；
  - 超时 / worker 数；"创建并开始"。
- 空态提供"导入题目/新建题目"。

### 3.2 题目详情（复用 `function/tasks/detail/page.tsx`）

- 头部：标题、题类、分值、状态、**Flag 徽标（已通过 / 未通过）**、计时、开始/停止；
  已设置预期 flag 时显示"预期 flag 已设置"（不显示值）。
- Tab（CTF 版）：
  - **总览**：题目信息、Flag 面板、进度/时间/token、worker 状态；
  - **任务树**（现有 exploration graph）；
  - **发现**（现有 findings，语义="阶段性突破"）；
  - **对话**（worker/planner transcript、活动流）；
  - **报告**（writeup）；
  - **设置**（LLM 链、预算、附件、重跑）。
- **不再默认显示**：assets、coverage、intercept、retests、sessions（远程目标需要时可保留 sessions）。

### 3.3 Flag 面板（新组件）

- 大字显示 accepted flag（成功状态）。
- 提交历史：value（可脱敏）、verdict（accepted/rejected/unverified）、worker、时间。
- unverified 行有"人工确认"按钮（调用同一停止函数）。
- 文案："**accepted 后任务立即停止**"。
- 状态横幅：accepted → "Flag 已通过，任务已停止"；开始/继续按钮禁用。

### 3.4 仪表盘（`dashboard/page.tsx`）

- CTF 概览：已解/总题数、按类别分布、活动题目数、最近通过的 flag、平均用时/token；
- 保留系统资源卡；
- 隐藏/折叠资产、漏洞、流量等渗透指标（或放到高级）。

### 3.5 对话（`chat/page.tsx`）

- 保留人机对话（mainagent/操作员提示）；可从题目详情跳转。
- 与题目的 worker/planner 活动打通（现有 SSE）。

### 3.6 系统设置

- 技能库：CTF 技能（12 个）默认可见；渗透技能可选；
- Agent：保留现有 agent/prompt 管理；CTF 默认提示词可编辑；
- LLM/MCP/工具：现有页面；MCP 预设加 Ghidra/angr/gdb/CyberChef。

## B4. 需要的前端组件 / API

### 新组件（建议路径）

| 组件 | 作用 |
| --- | --- |
| `components/ctf/challenge-form.tsx` | 新建/编辑题目（题类/分值/flag 规则/附件/target） |
| `components/ctf/flag-panel.tsx` | Flag 提交历史 + 人工确认 + 已停状态 |
| `components/ctf/challenge-meta.tsx` | 题类/分值/目标/计时等头部信息 |
| `components/ctf/challenge-files.tsx` | 附件上传/列表/下载 |
| `components/ctf/category-badge.tsx` | 题类徽标 |

### 类型与 API

- `lib/types.ts`：`Task` 增 `ctf` 字段（category/points/flag_status/required_flag_count 等）；
  新增 `FlagSubmission`。
- `lib/api.ts`：
  - 创建/更新题目（复用 tasks API + ctf 字段）；
  - 附件上传/列表/下载；
  - `GET /api/tasks/{id}/flags`；
  - `POST /api/tasks/{id}/flags/{id}/verify`（人工确认 unverified）。
- 后端 API 需先就绪（对应 Part A 的 flag/停止层）。

### 修改文件清单

- `web/src/app/(main)/function/tasks/page.tsx`（题单列 + 新建表单）
- `web/src/app/(main)/function/tasks/detail/page.tsx`（tab 条件化 + Flag 面板 + 停用状态）
- `web/src/app/(main)/dashboard/page.tsx`（CTF 概览）
- `web/src/navigation/sidebar/sidebar-items.ts`（分组/隐藏渗透菜单）
- `web/src/lib/types.ts`、`web/src/lib/api.ts`
- 新组件见上。
- 构建：`make build-frontend`（web build:static → server/webui/dist）→ 重新 `make build BYPASS=1`（embedui）。

## B5. 实施顺序

1. **P1（最小可用）**：题单列/新建表单 + 详情 Flag 面板 + accepted 停止状态 + 侧栏隐藏渗透项。
2. **P2**：仪表盘 CTF 概览、报告/writeup tab、附件 UI。
3. **P3**：多题/题单分组、平台导入（CTFd/GZCTF）、可选图表。

## B6. 验收

- 建题（带附件/预期 flag）→ 运行 → worker 提交 flag → accepted → UI 显示"已停止"，
  任务状态 done，后续无新活动。
- unverified 提交可在 UI 人工确认，确认后同样停止。
- 题类/分值/flag 状态在题单与详情一致；渗透页面默认隐藏但仍可访问。

---

## 待确认（与 docs/07 §6 合并）

1. 默认"第一个 accepted 即停"；多 flag 用 required_flag_count（默认 1）——确认？
2. 停止入口：`Engine.CompleteTaskOnFlag` + `AbortFlagAccepted`（推荐）；不靠 planner/提示词。
3. 前端路线：复用现有 tasks 页加 CTF 字段（推荐），还是新建 `/ctf` 路由？
4. 渗透菜单：默认隐藏/折叠（保留页面）——确认？
5. Flag 面板是否显示提交值（原样/脱敏）？（建议显示 value，便于复盘；可配置脱敏）

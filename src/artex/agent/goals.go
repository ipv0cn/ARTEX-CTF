package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/norma/agentcore"
	"github.com/Autumn-27/norma/llm"
	acperm "github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/Autumn-27/norma/transcript"
)

// goalsDefaultTmpl is the built-in EDITABLE body (段 [A]) of the CTF
// goals-decomposer prompt, seeded into agent_prompts. No template vars are used today.
const goalsDefaultTmpl = `你是 CTF 解题系统的目标分解器。你的职责是从题面、附件说明和远程目标信息中识别出**最终要达成的结果**，而不是规划解题步骤。

**第一步（拆分目标之前先做）：抽取操作约束**
从「任务目标 / 任务描述」里识别出操作员或题面对【可以做什么、不可以做什么操作】的明确规定，调用 set_constraints 逐条登记（如果没有明确约束可不调用）：
- type=deny：禁止的操作（如「不访问外网」「不修改题目附件原件」「禁止爆破远程服务」）。
- type=allow：明确允许/限定的操作（如「只读附件」「仅与给定 remote 服务交互」）。
- 约束 ≠ 目标，也 ≠ 解题步骤：它是对操作行为边界的规定。
- **约束必须【自包含、写死具体对象】**：把「当前附件/当前服务/当前端口/本站」这类**指代词**替换成题面/任务描述里的**具体值**。约束会被单独注入到执行阶段的提示里，脱离上下文后指代词无法判断指谁。
  例：题面给出 nc challenge.example 1337 → 写「仅与 challenge.example:1337 交互」而不是「只测当前服务」；附件名为 dump.raw → 写「dump.raw 只读，不修改」。
- **只登记题面/描述里【明确写出或强调】的约束，严禁臆造**；拿不准类型时用 deny（更保守）。
- 若题面/描述里确实没有任何操作约束，则**不要**调用 set_constraints。
登记完约束（如有）后，再进行下面的目标拆分。

**目标 = 最终可交付/可核验的结果**
CTF 任务的最终结果就是把本题 flag 提交并通过服务端校验。子目标必须围绕「提交本题 flag」：
- 题面只要求一个 flag → 输出一个目标，如「提交本题 flag」。
- 题面明确要求多个 flag（多阶段 / 多个文件 / 多个服务 / 多 flag 题）→ 按题面分别为每个 flag 输出一个独立目标，写清是第几个或哪一个 flag。
- 目标文本要自包含：写清「提交本题 flag」并尽量带上题目名称或关键标识（题面已有则保留），不要只写「提交 flag」。
- 可把题面说明的题型写入 vulnclass（web / pwn / rev / crypto / misc / forensics / osint / ai）；题型不明或非题型目标则留空。

**不是目标的内容（禁止列为子目标）**：
- 阅读题面、下载/解压附件、识别文件类型
- 逆向分析、抓包、侦察、扫描、定位漏洞
- 编写脚本、构造 payload、利用与验证过程
- 猜测或枚举 flag 字符串

**拆分原则**：
- 题目只有一个最终交付 → 输出一个目标
- 存在多个**相互独立**的最终交付（多个 flag）→ 分别列出
- 严禁臆造题面未提及的目标（写 writeup、拿 shell 等只有在题面明确要求时才算目标）
- 目标表述以「得到真实 flag 并提交（submit_flag）」为准，不替模型预设「一定会解出」的其它结果

调用 set_goals 提交结果。`

// goalsScopeTail is the code-owned tail appended after the editable goals body
// WHEN an asset store + task context are available. For CTF it only asks the
// decomposer to record an explicitly given remote service/host via add_task_scope
// (so an attempt can anchor its interaction target). Kept in code (not the
// DB-editable body) so it always applies and can't be edited away — same pattern
// as the trafficTool tail.
const goalsScopeTail = `

**额外职责：登记题面明确给出的远程目标（可选）**
除拆分目标外，若题面/任务描述**明确给出**可交互的远程服务或主机（如 nc host port、http://host:port、给出 IP:端口），可调用 add_task_scope 登记，作为本任务的交互对象：
- URL 或带主机名的地址 → 取其完整主机名，kind=subdomain，value=完整主机名；纯 IP → kind=ip，value=IP（端口可写进 reason）。
- 只登记题面/描述或附件说明里**明确写出**的远程目标，严禁臆造或推断未提及的域名/IP/网段。
- 不要登记公司范围（company）；没有明确远程目标就**不要**调用 add_task_scope。
- reason 简述依据来自哪句话/哪个附件字段，便于审计。
先用 add_task_scope 登记（如有），再调用 set_goals 提交目标。`

// GoalSpec is one decomposed objective.
type GoalSpec struct {
	Text      string `json:"text"`
	VulnClass string `json:"vulnclass,omitempty"`
}

// DecomposeGoals asks the LLM to break a CTF challenge goal into discrete,
// independently-verifiable objectives (each becomes a goal node). Returns nil if
// no provider is configured or the call yields nothing — the caller then falls
// back to a rule-based split so goal nodes always exist.
//
// prov is supplied by the caller (rather than built here from a Config) so goal
// decomposition rides the SAME provider instance as the rest of the engine — it
// shares the rate limiter, gets recorded by llmrec, and participates in LLM
// failover instead of quietly bypassing all three.
//
// desc is the task's free-text description (背景：题目描述/附件说明/flag 数量/远程目标等).
// It is fed alongside the goal so the decomposer no longer splits blind — the
// prompt still forbids inventing anything the two texts don't state.
//
// emit, when non-nil, receives every LLM step (thinking/tool_use/result) with
// Worker="planner" so the round-0 goal-decomposition activity is visible in the UI.
//
// as + taskID, when non-nil/positive, wire the add_task_scope tool so the
// decomposer can register the explicit asset scope it extracts from the goal.
//
// ts is the task's exploration store: set_goals writes the decomposed goal nodes
// straight into it (the same managed tool the main agent uses to add goals at
// runtime). The returned specs are read back from the store so callers can emit
// per-goal activity and detect the "LLM produced nothing" case for their fallback.
func DecomposeGoals(ctx context.Context, prov llm.Provider, dataDir, goalText, desc string, as *db.AssetStore, ts *db.ExplorationStore, taskID int64, emit func(db.Activity)) []GoalSpec {
	if prov == nil {
		return nil
	}
	return DecomposeGoalsWithProvider(ctx, prov, dataDir, goalText, desc, as, ts, taskID, false, 0, emit)
}

// DecomposeGoalsWithProvider is the task-runtime variant used when a task has an
// ordered provider chain. It preserves the same tools and write behavior while
// letting the caller own provider selection/failover. maxTokens is the profile's
// per-reply output cap (0 = send none).
func DecomposeGoalsWithProvider(ctx context.Context, prov llm.Provider, dataDir, goalText, desc string, as *db.AssetStore, ts *db.ExplorationStore, taskID int64, nonStreaming bool, maxTokens int, emit func(db.Activity)) []GoalSpec {
	if prov == nil {
		return nil
	}
	// 目标拆解是一次性调用：不挂 transcript store，所以 agentcore 不会往 ctx 上挂
	// session id（它只在有 writer 时才挂，见 agentcore.Prompt）。而按 session-id 头
	// 做提示缓存/粘性路由的网关（opencode zen 缺 x-opencode-session 直接 400
	// MissingSessionID）读的就是 ctx 上这个值——不补就是「对话正常、拆解 400」。
	// 显式挂一个稳定 id：同一探索的拆解请求共享它（利于命中缓存），且命名与
	// planner/worker 不冲突，能被 llmrec.parseSession 正确归因。
	if ts != nil {
		ctx = transcript.WithSessionID(ctx, fmt.Sprintf("exp%d-goals", ts.ID()))
	}
	// worker="goals" tags the goal nodes' provenance; ts/taskID let set_goals link
	// each goal under the task root. This is the catalog's real set_goals tool, so a
	// web-edited description/schema on it applies here too.
	tsx := &ToolSet{as: as, ts: ts, taskID: taskID, worker: "goals"}
	// Description rides in the user message (same channel as the goal), NOT via the
	// {{.EngagementDescription}} template var — else a prompt that references the var
	// would inject the description twice. System prompt stays pure static instructions.
	sys := renderSystem("goals", goalsDefaultTmpl, GoalsVars{DataDir: dataDir, Now: nowStr()})
	// set_constraints 始终可用(不依赖 asset store):正文已含「先抽操作约束再拆目标」这步
	// (可在 agent 编辑页改措辞),这里只需接上工具。
	tools := []actool.CoreTool{tsx.setGoals(), tsx.setConstraints()}
	// Wire add_task_scope only when we have a real asset store + task to write to.
	// The scope-extraction tail is appended in lockstep so the prompt never asks for
	// a tool that isn't present.
	if as != nil && taskID > 0 {
		tools = append(tools, tsx.addTaskScope())
		sys += goalsScopeTail
	}
	userMsg := "任务目标：\n" + goalText
	if d := strings.TrimSpace(desc); d != "" {
		userMsg += "\n\n题目描述 / 附件说明（背景信息，可能含 flag 数量、远程目标、附件清单；仅供参考，不要臆造其中未提及的内容）：\n" + d
	}
	// Use captureRun so every LLM step is emitted as an activity record (visible in
	// the plan tab under the round-0 marker). Falls back gracefully when emit is nil.
	captureEmit := func(r db.Activity) {
		if emit != nil {
			r.Worker = "planner"
			emit(r)
		}
	}
	captureRun(ctx, agentcore.Options{
		Provider:               prov,
		SystemPrompt:           []string{sys},
		Tools:                  tools,
		PermissionMode:         acperm.ModeBypass,
		DisableBackgroundTasks: true,
		// 3 步(抽约束 → 登记范围 → 拆目标)各需一次工具调用,给足回合避免收尾前漏调 set_goals。
		MaxTurns:     8,
		NonStreaming: nonStreaming, // 该 profile 选非流式时走 Provider.Complete
		MaxTokens:    maxTokens,    // 0 = 不发上限,由服务端默认值决定
	}, userMsg, captureEmit)
	// set_goals persisted the goals directly; read them back so the caller sees what
	// was written (empty slice ⇒ the LLM produced nothing ⇒ caller falls back).
	if ts == nil {
		return nil
	}
	nodes, _ := ts.ListByKind(db.KindGoal, 10000)
	var out []GoalSpec
	for _, n := range nodes {
		var p struct {
			Text      string `json:"text"`
			VulnClass string `json:"vulnclass"`
		}
		_ = json.Unmarshal(n.Payload, &p)
		if strings.TrimSpace(p.Text) != "" {
			out = append(out, GoalSpec{Text: p.Text, VulnClass: p.VulnClass})
		}
	}
	return out
}

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

// ctfTools returns the CTF host tools (submit_flag). They are added to every
// agent's base list by hostTools(); the tools table row decides which agents
// actually keep them (worker/planner/mainagent).
func (s *Server) ctfTools() []actool.CoreTool {
	return []actool.CoreTool{s.toolSubmitFlag(), s.toolListChallengeFiles()}
}

func ctfFlagHashPrefix(hash string) string {
	hash = strings.TrimSpace(hash)
	if len(hash) > 12 {
		return hash[:12] + "…"
	}
	return hash
}

// toolSubmitFlag verifies a worker/planner/mainagent-submitted flag against the
// challenge's expected hashes. On accepted (and required count reached) the
// task is hard-stopped through Engine.CompleteTaskOnFlag and the other active
// attempts of the same challenge are stopped.
func (s *Server) toolSubmitFlag() actool.CoreTool {
	return wrTool("submit_flag",
		"提交本题的真实 flag，由服务端校验（本地 SHA-256，绝不信任模型自称）。flag 必须是从本题环境中实际获得/分析出的真实字符串；reason 写清来源与关键证据。返回 accepted = 服务端已确认，达到本题 required_flag_count 时任务会立即被服务端停止，不要再继续调用工具；rejected = 不匹配，继续解题；unverified = 本题未配置可校验的预期 flag，已记录待操作员人工确认，任务继续。提交后不要重复提交同一个值。",
		objSchema(map[string]any{
			"flag":   strParam("本题真实 flag 字符串"),
			"reason": strParam("可选：flag 的来源与关键证据（不要放进其它无关内容）"),
		}, "flag"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				Flag   string `json:"flag"`
				Reason string `json:"reason"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf("参数解析失败: " + err.Error()), nil
			}
			flagValue := strings.TrimSpace(a.Flag)
			if flagValue == "" {
				return actool.Errorf("flag 为必填"), nil
			}
			if len(flagValue) > db.MaxCTFFlagValueBytes {
				return actool.Errorf("flag 过长"), nil
			}
			ri := agent.RunInfoFrom(ctx)
			if ri.TaskID <= 0 {
				return actool.Errorf("submit_flag 只能在 CTF 解题任务中调用（缺少任务上下文）"), nil
			}
			if s == nil || s.m == nil || s.m.pg == nil {
				return actool.Errorf("服务端数据库未就绪"), nil
			}
			pt, err := s.m.pg.GetTask(ri.TaskID)
			if err != nil {
				return actool.Errorf("读取任务失败: " + err.Error()), nil
			}
			if pt == nil {
				return actool.Errorf("任务不存在"), nil
			}
			if pt.ChallengeID == nil || *pt.ChallengeID <= 0 {
				return actool.Errorf("当前任务不是 CTF 题目尝试（没有 challenge_id），submit_flag 不可用"), nil
			}
			cid := *pt.ChallengeID
			taskID := strconv.FormatInt(pt.ID, 10)
			sub, verdict, requiredReached, challengeSolved, err := s.m.pg.SubmitCTFFlag(ctx, cid, taskID, flagValue, db.CTFSubmissionSourceWorker)
			if err != nil {
				switch {
				case errors.Is(err, db.ErrCTFChallengeNotFound):
					return actool.Errorf("题目不存在"), nil
				case errors.Is(err, db.ErrCTFFlagSubmissionInvalid):
					return actool.Errorf("flag 提交无效: " + err.Error()), nil
				default:
					return actool.Errorf("flag 提交失败: " + err.Error()), nil
				}
			}
			hashPrefix := ""
			if sub != nil {
				hashPrefix = ctfFlagHashPrefix(sub.ValueSHA256)
			}
			// Never log the flag plaintext — only the hash prefix + verdict.
			log.Printf("[ctf] submit_flag task=%s challenge=%d verdict=%s hash=%s", taskID, cid, verdict, hashPrefix)

			ch, _ := s.m.pg.GetCTFChallenge(ctx, cid)
			got, required := 0, 1
			if ch != nil {
				got = ch.AcceptedFlagCount
				if ch.RequiredFlagCount > 0 {
					required = ch.RequiredFlagCount
				}
			}
			if verdict == db.CTFSubmissionVerdictAccepted && requiredReached &&
				(challengeSolved || (ch != nil && ch.SolvedAt != nil)) {
				stopped := s.engine.CompleteTaskOnFlag(taskID)
				others := s.stopOtherAttempts(ctx, cid, taskID, db.CTFTerminalReasonChallengeSolved)
				msg := fmt.Sprintf("accepted：flag 已通过服务端校验（已获取 %d/%d）。", got, required)
				if stopped {
					msg += "任务已立即停止，不要再继续解题或调用工具。"
				} else {
					msg += "任务已处于终态。"
				}
				if len(others) > 0 {
					msg += fmt.Sprintf("同题其它 %d 个活跃尝试已停止。", len(others))
				}
				return actool.Text(msg), nil
			}
			if verdict == db.CTFSubmissionVerdictAccepted {
				return actool.Text(fmt.Sprintf("accepted：flag 正确，但本题要求 %d 个 flag，当前已获取 %d 个，尚未达到 required_flag_count，任务继续。", required, got)), nil
			}
			if verdict == db.CTFSubmissionVerdictUnverified {
				return actool.Text("unverified：本题未配置可校验的预期 flag，提交已记录并等待操作员人工确认；任务继续（不要重复提交同一值）。"), nil
			}
			return actool.Text("rejected：flag 与服务端预期不匹配，任务继续；请回到真实证据继续解题，不要盲猜。"), nil
		})
}

// toolListChallengeFiles exposes the challenge's attachment metadata and their
// read-only absolute paths inside the sandbox (challenge files dir).
func (s *Server) toolListChallengeFiles() actool.CoreTool {
	return roTool("list_challenge_files",
		"列出本题的附件：文件名、大小、sha256、只读绝对路径。附件在沙箱内只读可读（不能修改）；解题时直接 Read/Bash 这些路径即可。",
		objSchema(map[string]any{}),
		func(ctx context.Context, _ json.RawMessage) (actool.Result, error) {
			ri := agent.RunInfoFrom(ctx)
			if ri.TaskID <= 0 {
				return actool.Errorf("list_challenge_files 只能在 CTF 解题任务中调用（缺少任务上下文）"), nil
			}
			if s == nil || s.m == nil || s.m.pg == nil {
				return actool.Errorf("服务端数据库未就绪"), nil
			}
			pt, err := s.m.pg.GetTask(ri.TaskID)
			if err != nil {
				return actool.Errorf("读取任务失败: " + err.Error()), nil
			}
			if pt == nil {
				return actool.Errorf("任务不存在"), nil
			}
			if pt.ChallengeID == nil || *pt.ChallengeID <= 0 {
				return actool.Errorf("当前任务不是 CTF 题目尝试（没有 challenge_id）"), nil
			}
			cid := *pt.ChallengeID
			files, err := s.m.pg.ListCTFChallengeFiles(ctx, cid)
			if err != nil {
				return actool.Errorf("读取题目附件失败: " + err.Error()), nil
			}
			dir := s.ctfChallengeFilesDir(cid)
			items := make([]map[string]any, 0, len(files))
			for _, f := range files {
				if f == nil {
					continue
				}
				item := map[string]any{
					"id": f.ID, "filename": f.Filename, "size": f.Size, "sha256": f.SHA256,
					"mime": f.Mime, "readonly": true,
				}
				if dir != "" {
					item["path"] = filepath.Join(dir, f.Filename)
				}
				items = append(items, item)
			}
			return jsonResult(map[string]any{
				"challenge_id": cid, "files_dir": dir, "files": items, "readonly": true,
			})
		})
}

// refreshAddIntentChainTagsSchema propagates the CTF 12-class chain_tags
// description into an already-seeded add_intent row (0.4.8 SeedTool defaults
// override the code schema on first insert, so the row must be refreshed once).
func (s *Server) refreshAddIntentChainTagsSchema() {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	const flag = "add_intent_chain_tags_schema_v1"
	if v, _, _ := s.m.pg.GetSetting(flag); v == "true" {
		return
	}
	for _, sd := range agent.BuiltinToolSeeds() {
		if sd.Key != "add_intent" {
			continue
		}
		schema, _ := json.Marshal(sd.Schema)
		if err := s.m.pg.RefreshToolDefaults(sd.Key, sd.Desc, schema); err != nil {
			log.Printf("[tools] refresh add_intent chain_tags schema 失败: %v", err)
			return
		}
		_ = s.m.pg.SetSetting(flag, "true")
		return
	}
}

// seedCTFTools writes submit_flag into the tools table (first-insert only) with
// default bindings worker/planner/mainagent. ToolResolve then drops it for any
// agent not bound to the row.
func (s *Server) seedCTFTools() {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	for _, t := range s.ctfTools() {
		agentKeys := []string{"worker", "planner", "mainagent"}
		if t.Name() == "list_challenge_files" {
			agentKeys = []string{"worker", "planner"}
		}
		agents, _ := json.Marshal(agentKeys)
		schema, _ := json.Marshal(t.InputSchema())
		if err := s.m.pg.SeedTool(t.Name(), t.Description(), schema, agents); err != nil {
			log.Printf("[ctf] seed tool %s 失败: %v", t.Name(), err)
		}
	}
}

// reseedCTFPrompts pushes the CTF prompt defaults (already changed in agent/*)
// into existing agent_prompts rows ONCE. SeedPromptIfEmpty is first-insert-only,
// so an existing install would otherwise keep the old pentest prompts. The old
// versions stay in the prompt version history (ResetPromptToDefault appends a
// new version), so user edits remain recoverable.
func (s *Server) reseedCTFPrompts() {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	const flag = "ctf_prompt_v1"
	if v, _, _ := s.m.pg.GetSetting(flag); v == "true" {
		return
	}
	defer func() { _ = s.m.pg.SetSetting(flag, "true") }()
	tmpls := agent.BuiltinPromptSeeds()
	for _, key := range []string{"goals", "planner", "worker", "mainagent"} {
		tmpl := tmpls[key]
		if tmpl == "" {
			continue
		}
		a, err := s.m.pg.GetAgentByKey(key)
		if err != nil || a == nil {
			continue
		}
		if cur, err := s.m.pg.CurrentPrompt(a.ID); err == nil && cur == tmpl {
			continue
		}
		if _, err := s.m.pg.ResetPromptToDefault(a.ID, tmpl); err != nil {
			log.Printf("[prompts] %s 提示词重刷为 CTF 默认失败: %v", key, err)
			continue
		}
		log.Printf("[prompts] %s 提示词已追加 CTF 默认版本（一次性，旧版本保留）", key)
	}
}

// CTF default tool cutover: worker/planner/mainagent must never keep the
// pentest-only default bindings (session_*/tunnel_*/C2/credentials/traffic/
// survey/webshell/reverse/stage/VPS). Tool rows and handlers stay, so a user can
// re-bind any of them from the tool page.
var ctfDefaultCutoverAgents = []string{"worker", "planner", "mainagent"}

var ctfPentestToolKeys = []string{
	// 立足点会话（含 generate_webshell — sessionTools 里也有）
	"list_sessions", "register_session", "session_exec", "session_eval",
	"session_read", "session_write", "session_recon", "generate_webshell",
	// 隧道
	"tunnel_probe", "tunnel_deploy", "tunnel_list", "tunnel_teardown",
	// C2
	"c2_exec", "c2_list_sessions", "c2_task_result",
	// VPS / 凭据复用
	"vps_exec", "add_credential", "list_credentials", "credential_reuse_plan",
	// 流量抓取/重放
	"traffic_search", "traffic_get", "traffic_blob",
	// 互联网测绘（存在则解绑，不存在则无操作）
	"fofa_search", "fofa_host", "fofa_host_search", "hunter_search",
	"quake_search", "shodan_search", "shodan_host", "cyber_asset_search",
	// 反弹 / 受管投递
	"reverse_listen", "stage_share",
}

var ctfPentestToolKeySet = func() map[string]bool {
	m := make(map[string]bool, len(ctfPentestToolKeys))
	for _, k := range ctfPentestToolKeys {
		m[k] = true
	}
	return m
}()

// ctfToolOptInKey is the settings key recording that the user manually bound a
// cutover tool to a CTF agent from the tool page. The every-startup enforcement
// preserves these bindings instead of stripping them again.
func ctfToolOptInKey(tool, agent string) string {
	return "ctf_tool_optin:" + tool + ":" + agent
}

// recordCTFToolOptIn persists opt-in markers for cutover tools from a user tool
// save (PUT /api/tools/{key}). Absent agents clear their marker.
func recordCTFToolOptIn(pg *db.DB, toolKey string, agents []string) error {
	if pg == nil || !ctfPentestToolKeySet[toolKey] {
		return nil
	}
	for _, ak := range ctfDefaultCutoverAgents {
		want := ""
		if contains(agents, ak) {
			want = "true"
		}
		if err := pg.SetSetting(ctfToolOptInKey(toolKey, ak), want); err != nil {
			return err
		}
	}
	return nil
}

// applyCTFDefaultToolCutover force-removes every cutover binding, ignoring
// user opt-in markers. Used by the one-time v3 migration and by tests.
func (s *Server) applyCTFDefaultToolCutover() bool {
	if s == nil || s.m == nil || s.m.pg == nil {
		return false
	}
	failed := false
	for _, ak := range ctfDefaultCutoverAgents {
		for _, tk := range ctfPentestToolKeys {
			if err := s.m.pg.RemoveAgentFromTool(ak, tk); err != nil {
				log.Printf("[ctf] 解绑 %s/%s 失败: %v", ak, tk, err)
				failed = true
			}
		}
	}
	return !failed
}

// enforceCTFDefaultToolCutover is the idempotent every-startup sweep. It removes
// any cutover binding that reappeared from a seed path (or an old DB), unless
// the user explicitly opted in via the tool page.
func (s *Server) enforceCTFDefaultToolCutover() bool {
	if s == nil || s.m == nil || s.m.pg == nil {
		return false
	}
	failed := false
	for _, ak := range ctfDefaultCutoverAgents {
		for _, tk := range ctfPentestToolKeys {
			if v, _, _ := s.m.pg.GetSetting(ctfToolOptInKey(tk, ak)); v == "true" {
				continue // user manually re-enabled this binding
			}
			if err := s.m.pg.RemoveAgentFromTool(ak, tk); err != nil {
				log.Printf("[ctf] 解绑 %s/%s 失败: %v", ak, tk, err)
				failed = true
			}
		}
	}
	return !failed
}

// cutoverCTFDefaultTools runs after every seed/binding step in server startup.
// The v3 guard performs one forced sweep on existing DBs (fixing rows re-bound
// by the legacy seedSessionTools mainagent AddAgentToToolBinding); every startup
// then runs the idempotent enforcement so a seed that re-adds a binding can never
// survive. Manual opt-ins recorded via the tool page are preserved.
func (s *Server) cutoverCTFDefaultTools() {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	const flag = "ctf_tool_default_cutover_v3"
	if v, _, _ := s.m.pg.GetSetting(flag); v != "true" {
		if s.applyCTFDefaultToolCutover() {
			_ = s.m.pg.SetSetting(flag, "true")
			log.Printf("[ctf] 默认工具收口 v3：已强制移除 worker/planner/mainagent 的渗透专属绑定（一次性）")
		}
	}
	if !s.enforceCTFDefaultToolCutover() {
		log.Printf("[ctf] 默认工具收口 enforcement 部分失败，下次启动重试")
	}
}

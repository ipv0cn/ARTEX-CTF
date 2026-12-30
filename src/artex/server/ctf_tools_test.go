package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"strconv"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

func TestCTFSubmitFlagRequiresTaskAndChallengeContext(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	tool := ctfSubmitFlagTool(t, s)

	// No RunInfo at all.
	res, err := tool.Call(context.Background(), json.RawMessage(`{"flag":"flag{x}"}`), nil)
	if err != nil || !res.IsError || !strings.Contains(res.Flatten(), "缺少任务上下文") {
		t.Fatalf("no runinfo result=%q isErr=%v err=%v", res.Flatten(), res.IsError, err)
	}

	// Missing flag before looking at the task context.
	ctxWithRun := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: 12345})
	res, err = tool.Call(ctxWithRun, json.RawMessage(`{}`), nil)
	if err != nil || !res.IsError || !strings.Contains(res.Flatten(), "flag 为必填") {
		t.Fatalf("missing flag result=%q isErr=%v err=%v", res.Flatten(), res.IsError, err)
	}

	// A non-CTF task has no challenge_id.
	plain, err := m.CreateTask("plain task", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	tid, _ := strconv.ParseInt(plain.ID, 10, 64)
	t.Cleanup(func() { _ = m.pg.DeleteTask(tid) })
	res = ctfCallSubmitFlag(t, s, tid, "flag{x}")
	if !res.IsError || !strings.Contains(res.Flatten(), "不是 CTF") {
		t.Fatalf("non-CTF task result=%q isErr=%v", res.Flatten(), res.IsError)
	}
}

func TestCTFSeedCTFToolsBindings(t *testing.T) {
	pg := openTestPG(t)
	m := &Manager{pg: pg, dir: t.TempDir()}
	s := &Server{m: m, engine: NewEngine(m), dataDir: t.TempDir()}
	s.seedCTFTools()

	row, err := pg.GetTool("submit_flag")
	if err != nil || row == nil {
		t.Fatalf("submit_flag row missing: %v %v", row, err)
	}
	for _, want := range []string{"worker", "planner", "mainagent"} {
		if !contains(row.Agents, want) {
			t.Fatalf("submit_flag agents=%v, missing %s", row.Agents, want)
		}
	}
	if contains(row.Agents, "pentest") || contains(row.Agents, "exploit") {
		t.Fatalf("submit_flag should not default-bind penetration agents: %v", row.Agents)
	}
	listRow, err := pg.GetTool("list_challenge_files")
	if err != nil || listRow == nil {
		t.Fatalf("list_challenge_files row missing: %v %v", listRow, err)
	}
	if !contains(listRow.Agents, "worker") || !contains(listRow.Agents, "planner") {
		t.Fatalf("list_challenge_files agents=%v, want worker+planner", listRow.Agents)
	}
	if contains(listRow.Agents, "mainagent") {
		t.Fatalf("list_challenge_files should not default-bind mainagent: %v", listRow.Agents)
	}
	// 0.4.8 SeedTool override: the refreshed add_intent schema advertises the CTF
	// chain_tags classes.
	s.refreshAddIntentChainTagsSchema()
	addIntent, err := pg.GetTool("add_intent")
	if err != nil || addIntent == nil {
		t.Fatalf("add_intent row missing: %v %v", addIntent, err)
	}
	if !strings.Contains(string(addIntent.Schema), "crypto/misc/forensics/osint/ai") {
		t.Fatalf("add_intent chain_tags schema not refreshed: %s", addIntent.Schema)
	}

	// ToolResolve filters by the tools-table binding: unbound agents never see it.
	oldResolve := agent.ToolResolve
	t.Cleanup(func() { agent.ToolResolve = oldResolve })
	wireTools(pg, nil)
	if agent.ToolResolve == nil {
		t.Fatal("wireTools did not install ToolResolve")
	}
	base := []actool.CoreTool{s.toolSubmitFlag()}
	if got := agent.ToolResolve(context.Background(), "definitely-unbound-agent", base); len(got) != 0 {
		t.Fatalf("unbound agent received submit_flag: %d", len(got))
	}
	found := false
	for _, tl := range agent.ToolResolve(context.Background(), "worker", base) {
		if tl.Name() == "submit_flag" {
			found = true
		}
	}
	if !found {
		t.Fatal("worker did not receive submit_flag from ToolResolve")
	}
}

func TestCTFSubmitFlagLogRedaction(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "log redaction", "misc", []string{"flag{super-secret-value}"}, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	tid, _ := strconv.ParseInt(task.ID, 10, 64)
	_ = m.SetTaskStatus(task.ID, "running")

	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	res := ctfCallSubmitFlag(t, s, tid, "flag{super-secret-value}")
	log.SetOutput(old)

	if res.IsError {
		t.Fatalf("submit failed: %s", res.Flatten())
	}
	logged := buf.String()
	if strings.Contains(logged, "flag{super-secret-value}") {
		t.Fatalf("log leaked the flag plaintext: %s", logged)
	}
	if !strings.Contains(logged, "verdict=accepted") || !strings.Contains(logged, "hash=") {
		t.Fatalf("log missing verdict/hash prefix: %s", logged)
	}
}

func TestCTFDefaultCutoverAndPromptMigration(t *testing.T) {
	pg := openTestPG(t)
	m := &Manager{pg: pg, dir: t.TempDir()}
	s := &Server{m: m, engine: NewEngine(m), dataDir: t.TempDir()}

	// Tool cutover: a fresh guard removes penetration-only default bindings.
	cutKeys := []string{"session_exec", "tunnel_deploy", "traffic_search", "generate_webshell"}
	for _, key := range cutKeys {
		for _, ak := range []string{"worker", "planner", "mainagent"} {
			if err := pg.SetSetting(ctfToolOptInKey(key, ak), ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := pg.SetSetting("ctf_tool_default_cutover_v3", ""); err != nil {
		t.Fatal(err)
	}
	if err := pg.AddAgentToToolBinding("worker", []string{"session_exec", "tunnel_deploy", "traffic_search", "generate_webshell"}); err != nil {
		t.Fatal(err)
	}
	s.cutoverCTFDefaultTools()
	for _, key := range cutKeys {
		row, err := pg.GetTool(key)
		if err != nil {
			t.Fatal(err)
		}
		if row == nil {
			continue // tool not seeded on this DB
		}
		if contains(row.Agents, "worker") {
			t.Fatalf("%s still bound to worker after cutover: %v", key, row.Agents)
		}
	}
	if v, _, _ := pg.GetSetting("ctf_tool_default_cutover_v3"); v != "true" {
		t.Fatalf("cutover guard not set: %q", v)
	}
	// submit_flag is not touched by the cutover.
	if row, _ := pg.GetTool("submit_flag"); row != nil && !contains(row.Agents, "worker") {
		t.Fatalf("submit_flag lost its worker binding: %v", row.Agents)
	}

	// Prompt refresh: with a fresh guard, worker prompt equals the CTF default.
	if err := pg.SetSetting("ctf_prompt_v1", ""); err != nil {
		t.Fatal(err)
	}
	s.reseedCTFPrompts()
	if v, _, _ := pg.GetSetting("ctf_prompt_v1"); v != "true" {
		t.Fatalf("prompt guard not set: %q", v)
	}
	a, err := pg.GetAgentByKey("worker")
	if err != nil || a == nil {
		t.Fatalf("worker agent missing: %v", err)
	}
	cur, err := pg.CurrentPrompt(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := agent.BuiltinPromptSeeds()["worker"]; cur != want {
		t.Fatalf("worker prompt was not refreshed to the CTF default")
	}

	// Guarded: a second run does nothing (setting stays true).
	s.cutoverCTFDefaultTools()
	s.reseedCTFPrompts()
}

func TestCTFListChallengeFilesTool(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "list files tool", "misc", nil, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	tid, _ := strconv.ParseInt(task.ID, 10, 64)
	if _, err := m.pg.AddCTFChallengeFile(context.Background(), &db.CTFChallengeFile{
		ChallengeID: ch.ID, Filename: "hint.txt", Size: 5,
		SHA256: db.HashCTFFlagValue("hello", true), StoragePath: "ctf/challenges/x/files/hint.txt", Mime: "text/plain",
	}); err != nil {
		t.Fatalf("add file: %v", err)
	}
	var tool actool.CoreTool
	for _, tl := range s.ctfTools() {
		if tl.Name() == "list_challenge_files" {
			tool = tl
		}
	}
	if tool == nil {
		t.Fatal("list_challenge_files tool not found")
	}
	ctx := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: tid})
	res, err := tool.Call(ctx, json.RawMessage(`{}`), nil)
	if err != nil || res.IsError {
		t.Fatalf("list_challenge_files failed: %q err=%v", res.Flatten(), err)
	}
	out := res.Flatten()
	if !strings.Contains(out, "hint.txt") || !strings.Contains(out, s.ctfChallengeFilesDir(ch.ID)) {
		t.Fatalf("list_challenge_files output missing filename/path: %s", out)
	}

	// Non-CTF task → clear error.
	plain, err := m.CreateTask("plain", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	ptid, _ := strconv.ParseInt(plain.ID, 10, 64)
	t.Cleanup(func() { _ = m.pg.DeleteTask(ptid) })
	ctx2 := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: ptid})
	res, err = tool.Call(ctx2, json.RawMessage(`{}`), nil)
	if err != nil || !res.IsError || !strings.Contains(res.Flatten(), "不是 CTF") {
		t.Fatalf("non-CTF list_challenge_files result=%q isErr=%v err=%v", res.Flatten(), res.IsError, err)
	}
}

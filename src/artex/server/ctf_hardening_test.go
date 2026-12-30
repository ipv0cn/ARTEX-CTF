package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/norma/llm"
)

func TestCTFFailClosedSandbox(t *testing.T) {
	sb := ctfFailClosedSandbox()
	if sb == nil || !sb.Active() {
		t.Fatal("fail-closed sandbox not active")
	}
	if err := sb.Validate(); err == nil {
		t.Fatal("fail-closed sandbox config should be invalid")
	}
	hook := agent.WithSandboxHook(nil, sb)
	block, msg, _ := hook.PreToolUse(context.Background(), "Bash", []byte(`{"command":"id"}`))
	if !block {
		t.Fatalf("fail-closed sandbox did not block Bash (msg=%q)", msg)
	}
	block, msg, _ = hook.PreToolUse(context.Background(), "Read", []byte(`{"file_path":"/etc/passwd"}`))
	if !block {
		t.Fatalf("fail-closed sandbox did not block Read (msg=%q)", msg)
	}

	// Missing challenge → ctfSandboxForTask returns the fail-closed sandbox.
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	missing := int64(1 << 60)
	sb2 := s.ctfSandboxForTask(&Task{ID: "1", ChallengeID: &missing})
	if sb2 == nil || sb2.Validate() == nil {
		t.Fatalf("missing challenge must produce a failing (fail-closed) sandbox: %v", sb2)
	}
}

func TestCTFStopAttemptCancelsRuntimeAndBlocksRerun(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "runtime cancel", "web", []string{"flag{runtime}"}, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	_ = m.SetTaskStatus(task.ID, "running")

	var calls int64
	prov := retestProvider{complete: func(context.Context, llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
		atomic.AddInt64(&calls, 1)
		return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{llm.TextBlock("should not run")}}, "end_turn", llm.Usage{}, nil
	}}
	pl := agent.NewPlanner(prov, "test-model", m.dir, nil, 10000, 2)
	wk := agent.NewWorker(prov, "test-model", m.dir, nil, 10000, 2)
	wk.SetNonStreaming(func() bool { return true })
	pl.SetLicenseCheck(func() bool { return true })
	wk.SetLicenseCheck(func() bool { return true })
	s.engine.SetAuthoritativeAgentResolver(func(*Task) (*agent.Planner, *agent.Worker) { return pl, wk })

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	s.engine.Run(runCtx, task)
	if !s.engine.Started(task.ID) {
		t.Fatal("engine loops did not start for the running task")
	}

	if !s.engine.StopAttempt(task.ID, db.CTFTerminalReasonUserStop) {
		t.Fatal("StopAttempt did not win")
	}
	snap := task.lifecycleSnapshot()
	if snap.Status != "failed" || snap.TerminalReason != db.CTFTerminalReasonUserStop {
		t.Fatalf("after stop status=%q reason=%q", snap.Status, snap.TerminalReason)
	}

	// Re-triggering Run on the now-terminal attempt must not start loops again.
	intentID, err := task.Store.AddNode(db.KindIntent, map[string]any{"summary": "must not run after stop"}, 5, "open", "seed", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.engine.Run(runCtx, task)
	time.Sleep(1 * time.Second)
	if got := atomic.LoadInt64(&calls); got != 0 {
		t.Fatalf("LLM calls after stopped attempt re-Run=%d, want 0", got)
	}
	node, err := task.Store.GetNode(intentID)
	if err != nil || node == nil || node.State != "open" {
		t.Fatalf("intent state=%v err=%v, want open (no worker claims)", node, err)
	}
	runCancel()
	s.engine.StopTask(task.ID)
}

func TestCTFTerminalAttemptCannotRevive(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "no revive", "web", []string{"flag{no-revive}"}, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	tid, _ := strconv.ParseInt(task.ID, 10, 64)
	_ = m.SetTaskStatus(task.ID, "running")
	if !s.engine.StopAttempt(task.ID, db.CTFTerminalReasonUserStop) {
		t.Fatal("stop failed")
	}

	// Direct admission must reject reviving a terminal CTF attempt.
	if err := m.ApplyTaskAdmission(task.ID, "failed", "running", false, "resume", false); err == nil ||
		!strings.Contains(err.Error(), "CTF 尝试已终态") {
		t.Fatalf("ApplyTaskAdmission err=%v, want CTF terminal rejection", err)
	}
	s.reviveTask(task)
	if snap := task.lifecycleSnapshot(); snap.Status != "failed" {
		t.Fatalf("reviveTask changed status to %q", snap.Status)
	}
	_ = tid
}

func TestCTFTerminalAttemptGoalsAPIRejected(t *testing.T) {
	s, m, token := newCTFTestServer(t)
	ch := ctfTestCreateChallenge(t, m, "goals api no revive", "web", []string{"flag{goals}"}, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	_ = m.SetTaskStatus(task.ID, "running")
	if !s.engine.StopAttempt(task.ID, db.CTFTerminalReasonUserStop) {
		t.Fatal("stop failed")
	}
	code, body := ctfTestDo(t, s.Handler(), token, http.MethodPost, "/api/tasks/"+task.ID+"/goals", map[string]any{"text": "new goal"})
	if code != http.StatusConflict {
		t.Fatalf("addGoal on terminal CTF attempt status=%d body=%s", code, body)
	}
	// Normal stop endpoint still refuses a second stop.
	code, _ = ctfTestDo(t, s.Handler(), token, http.MethodPost, "/api/tasks/"+task.ID+"/control", map[string]any{"action": "stop"})
	if code != http.StatusConflict {
		t.Fatalf("repeat stop status=%d, want 409", code)
	}
}

func TestCTFPlannerCannotFinishWithoutSolvedFlag(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "no premature done", "misc", []string{"flag{later}"}, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	_ = m.SetTaskStatus(task.ID, "running")
	// Goal already marked met (as prove_goal would) but challenge is NOT solved.
	if _, err := task.Store.AddNode(db.KindGoal, map[string]any{"text": ctfAttemptGoal}, 0, "met", "system", nil); err != nil {
		t.Fatal(err)
	}

	var calls int64
	prov := retestProvider{complete: func(context.Context, llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
		atomic.AddInt64(&calls, 1)
		return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{llm.TextBlock("noop")}}, "end_turn", llm.Usage{}, nil
	}}
	pl := agent.NewPlanner(prov, "test-model", m.dir, nil, 10000, 2)
	wk := agent.NewWorker(prov, "test-model", m.dir, nil, 10000, 2)
	wk.SetNonStreaming(func() bool { return true })
	pl.SetLicenseCheck(func() bool { return true })
	wk.SetLicenseCheck(func() bool { return true })
	s.engine.SetAuthoritativeAgentResolver(func(*Task) (*agent.Planner, *agent.Worker) { return pl, wk })

	runCtx, runCancel := context.WithCancel(context.Background())
	s.engine.Run(runCtx, task)
	time.Sleep(1300 * time.Millisecond)
	runCancel()
	s.engine.StopTask(task.ID)

	if snap := task.lifecycleSnapshot(); snap.Status != "running" {
		t.Fatalf("CTF attempt finished without challenge.solved_at: status=%q", snap.Status)
	}
	if got := atomic.LoadInt64(&calls); got != 0 {
		t.Fatalf("planner LLM calls=%d, want 0 (goalless guard must return before Plan)", got)
	}
	if n := ctfCountSummary(ctfActivitySummaries(t, task), "flag 尚未通过服务端校验，任务不会结束；继续解题"); n == 0 {
		t.Fatalf("missing CTF not-solved guard activity: %v", ctfActivitySummaries(t, task))
	}
}

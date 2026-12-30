package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/norma/llm"
	actool "github.com/Autumn-27/norma/tool"
)

func ctfSubmitFlagTool(t *testing.T, s *Server) actool.CoreTool {
	t.Helper()
	for _, tl := range s.ctfTools() {
		if tl.Name() == "submit_flag" {
			return tl
		}
	}
	t.Fatal("submit_flag tool not found")
	return nil
}

func ctfCallSubmitFlag(t *testing.T, s *Server, taskID int64, flagValue string) actool.Result {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{"flag": flagValue, "reason": "unit test evidence"})
	ctx := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: taskID})
	res, err := ctfSubmitFlagTool(t, s).Call(ctx, payload, nil)
	if err != nil {
		t.Fatalf("submit_flag call error: %v", err)
	}
	return res
}

func ctfActivitySummaries(t *testing.T, task *Task) []string {
	t.Helper()
	items, _, err := task.Store.ActivityList(nil, 0, 200)
	if err != nil {
		t.Fatalf("activity list: %v", err)
	}
	out := make([]string, 0, len(items))
	for _, a := range items {
		out = append(out, a.Summary)
	}
	return out
}

func ctfCountSummary(items []string, want string) int {
	n := 0
	for _, s := range items {
		if s == want {
			n++
		}
	}
	return n
}

func TestCTFSubmitFlagAcceptedHardStop(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "hard stop", "web", []string{"flag{stop}"}, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	tid, _ := strconv.ParseInt(task.ID, 10, 64)
	if err := m.SetTaskStatus(task.ID, "running"); err != nil {
		t.Fatal(err)
	}
	goalID, err := task.Store.AddNode(db.KindGoal, map[string]any{"text": ctfAttemptGoal}, 0, "open", "system", nil)
	if err != nil {
		t.Fatalf("seed goal: %v", err)
	}

	res := ctfCallSubmitFlag(t, s, tid, "flag{stop}")
	if res.IsError {
		t.Fatalf("submit_flag returned error: %s", res.Flatten())
	}
	text := res.Flatten()
	if !strings.Contains(text, "accepted") || !strings.Contains(text, "立即停止") {
		t.Fatalf("accepted message=%q", text)
	}

	snap := task.lifecycleSnapshot()
	if snap.Status != "done" || snap.TerminalReason != db.CTFTerminalReasonFlagAccepted {
		t.Fatalf("live task status=%q terminal_reason=%q", snap.Status, snap.TerminalReason)
	}
	persisted, err := m.pg.GetTask(tid)
	if err != nil || persisted == nil {
		t.Fatal(err)
	}
	if persisted.Status != "done" || persisted.TerminalReason != db.CTFTerminalReasonFlagAccepted {
		t.Fatalf("persisted task status=%q terminal_reason=%q", persisted.Status, persisted.TerminalReason)
	}
	reloaded, _ := m.pg.GetCTFChallenge(context.Background(), ch.ID)
	if reloaded == nil || reloaded.SolvedAt == nil {
		t.Fatalf("challenge not marked solved: %+v", reloaded)
	}
	goalNode, gerr := task.Store.GetNode(goalID)
	if gerr != nil || goalNode == nil || goalNode.State != "met" {
		t.Fatalf("seeded goal state=%v err=%v, want met after accepted", goalNode, gerr)
	}

	// Idempotent: a second complete attempt is a no-op.
	if s.engine.CompleteTaskOnFlag(task.ID) {
		t.Fatal("CompleteTaskOnFlag won twice")
	}
	if n := ctfCountSummary(ctfActivitySummaries(t, task), "flag 已通过校验，任务立即停止"); n != 1 {
		t.Fatalf("flag stop activity count=%d, want 1", n)
	}
}

func TestCTFSubmitFlagUnverifiedThenOperatorVerify(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "unverified path", "misc", nil, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	tid, _ := strconv.ParseInt(task.ID, 10, 64)
	_ = m.SetTaskStatus(task.ID, "running")

	res := ctfCallSubmitFlag(t, s, tid, "flag{human-only}")
	if res.IsError || !strings.Contains(res.Flatten(), "unverified") {
		t.Fatalf("unverified result=%q err=%v", res.Flatten(), res.IsError)
	}
	if task.lifecycleSnapshot().Status != "running" {
		t.Fatalf("unverified submission stopped the task: %q", task.lifecycleSnapshot().Status)
	}
	if task.lifecycleSnapshot().TerminalReason != "" {
		t.Fatalf("unverified submission set terminal_reason=%q", task.lifecycleSnapshot().TerminalReason)
	}
	subs, err := m.pg.ListCTFFlagSubmissions(context.Background(), ch.ID)
	if err != nil || len(subs) != 1 || subs[0].Verdict != db.CTFSubmissionVerdictUnverified {
		t.Fatalf("submissions=%+v err=%v", subs, err)
	}
	if subs[0].Value != "flag{human-only}" {
		t.Fatalf("unverified submission must keep the value for UI/confirmation: %+v", subs[0])
	}

	// Operator confirmation goes through the same stop path.
	subID := subs[0].ID
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.SetPathValue("id", strconv.FormatInt(ch.ID, 10))
	req.SetPathValue("sid", strconv.FormatInt(subID, 10))
	rec := httptest.NewRecorder()
	s.ctfVerifySubmission(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify status=%d body=%s", rec.Code, rec.Body.String())
	}
	var verifyResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &verifyResp); err != nil {
		t.Fatal(err)
	}
	if verifyResp["challenge_solved"] != true || verifyResp["task_stopped"] != true {
		t.Fatalf("verify response=%s", rec.Body.String())
	}
	snap := task.lifecycleSnapshot()
	if snap.Status != "done" || snap.TerminalReason != db.CTFTerminalReasonFlagAccepted {
		t.Fatalf("after verify task status=%q reason=%q", snap.Status, snap.TerminalReason)
	}
}

func TestCTFSubmitFlagRejectedContinues(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "rejected path", "web", []string{"flag{right}"}, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	tid, _ := strconv.ParseInt(task.ID, 10, 64)
	_ = m.SetTaskStatus(task.ID, "running")

	res := ctfCallSubmitFlag(t, s, tid, "flag{wrong}")
	if res.IsError || !strings.Contains(res.Flatten(), "rejected") {
		t.Fatalf("rejected result=%q", res.Flatten())
	}
	if task.lifecycleSnapshot().Status != "running" {
		t.Fatalf("rejected submission stopped the task: %q", task.lifecycleSnapshot().Status)
	}
	if reloaded, _ := m.pg.GetCTFChallenge(context.Background(), ch.ID); reloaded.SolvedAt != nil {
		t.Fatal("rejected submission marked the challenge solved")
	}
	// A rejected submission must not persist the plaintext value.
	subs, _ := m.pg.ListCTFFlagSubmissions(context.Background(), ch.ID)
	if len(subs) != 1 || subs[0].Value != "" || subs[0].Verdict != db.CTFSubmissionVerdictRejected {
		t.Fatalf("rejected submission row=%+v", subs)
	}
}

func TestCTFSubmitFlagRequiredMultiple(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "multi flag", "crypto", []string{"flag{one}", "flag{two}"}, 2)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	tid, _ := strconv.ParseInt(task.ID, 10, 64)
	_ = m.SetTaskStatus(task.ID, "running")

	res := ctfCallSubmitFlag(t, s, tid, "flag{one}")
	if res.IsError || !strings.Contains(res.Flatten(), "accepted") || strings.Contains(res.Flatten(), "立即停止") {
		t.Fatalf("first flag result=%q, want accepted without stop", res.Flatten())
	}
	if task.lifecycleSnapshot().Status != "running" {
		t.Fatalf("first of two required flags stopped the task: %q", task.lifecycleSnapshot().Status)
	}
	if reloaded, _ := m.pg.GetCTFChallenge(context.Background(), ch.ID); reloaded.SolvedAt != nil {
		t.Fatal("first of two required flags marked the challenge solved")
	}

	res = ctfCallSubmitFlag(t, s, tid, "flag{two}")
	if res.IsError || !strings.Contains(res.Flatten(), "accepted") || !strings.Contains(res.Flatten(), "立即停止") {
		t.Fatalf("second flag result=%q, want accepted+stop", res.Flatten())
	}
	if task.lifecycleSnapshot().Status != "done" {
		t.Fatalf("second flag task status=%q, want done", task.lifecycleSnapshot().Status)
	}
	if reloaded, _ := m.pg.GetCTFChallenge(context.Background(), ch.ID); reloaded.SolvedAt == nil {
		t.Fatal("second flag did not mark the challenge solved")
	}
}

func TestCTFSubmitFlagStopsOtherAttempts(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "same challenge attempts", "misc", []string{"flag{multi-attempt}"}, 1)
	taskA := ctfTestAttemptTask(t, m, ch.ID, 1)
	taskB := ctfTestAttemptTask(t, m, ch.ID, 2)
	_ = m.SetTaskStatus(taskA.ID, "running")
	_ = m.SetTaskStatus(taskB.ID, "running")
	tidA, _ := strconv.ParseInt(taskA.ID, 10, 64)

	res := ctfCallSubmitFlag(t, s, tidA, "flag{multi-attempt}")
	if res.IsError || !strings.Contains(res.Flatten(), "立即停止") {
		t.Fatalf("submit result=%q", res.Flatten())
	}
	snapA, snapB := taskA.lifecycleSnapshot(), taskB.lifecycleSnapshot()
	if snapA.Status != "done" || snapA.TerminalReason != db.CTFTerminalReasonFlagAccepted {
		t.Fatalf("taskA status=%q reason=%q", snapA.Status, snapA.TerminalReason)
	}
	if snapB.Status != "failed" || snapB.TerminalReason != db.CTFTerminalReasonChallengeSolved {
		t.Fatalf("taskB status=%q reason=%q (want failed/challenge_solved)", snapB.Status, snapB.TerminalReason)
	}
	if !strings.Contains(res.Flatten(), "活跃尝试已停止") {
		t.Fatalf("result did not mention stopped attempts: %q", res.Flatten())
	}
}

func TestCTFCompleteTaskOnFlagConcurrentOnce(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "concurrent accept", "web", []string{"flag{race}"}, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	_ = m.SetTaskStatus(task.ID, "running")

	const n = 8
	var wins int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if s.engine.CompleteTaskOnFlag(task.ID) {
				atomic.AddInt64(&wins, 1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if wins != 1 {
		t.Fatalf("CompleteTaskOnFlag wins=%d, want exactly 1", wins)
	}
	if n := ctfCountSummary(ctfActivitySummaries(t, task), "flag 已通过校验，任务立即停止"); n != 1 {
		t.Fatalf("flag stop activity count=%d, want 1", n)
	}
	if snap := task.lifecycleSnapshot(); snap.Status != "done" || snap.TerminalReason != db.CTFTerminalReasonFlagAccepted {
		t.Fatalf("task status=%q reason=%q", snap.Status, snap.TerminalReason)
	}
}

func TestCTFNoNewPlannerOrLLMAfterFlag(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newCTFMinimalServer(t, m)
	ch := ctfTestCreateChallenge(t, m, "no new planner", "web", []string{"flag{quiet}"}, 1)
	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	tid, _ := strconv.ParseInt(task.ID, 10, 64)
	_ = m.SetTaskStatus(task.ID, "running")

	// An open intent that would normally be claimed by a worker loop.
	intentID, err := task.Store.AddNode(db.KindIntent, map[string]any{"summary": "should never run after flag"}, 5, "open", "seed", nil)
	if err != nil {
		t.Fatalf("seed intent: %v", err)
	}

	var calls int64
	prov := retestProvider{complete: func(context.Context, llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
		atomic.AddInt64(&calls, 1)
		return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{llm.TextBlock("should not be called")}}, "end_turn", llm.Usage{}, nil
	}}
	pl := agent.NewPlanner(prov, "test-model", m.dir, nil, 10000, 2)
	wk := agent.NewWorker(prov, "test-model", m.dir, nil, 10000, 2)
	wk.SetNonStreaming(func() bool { return true })
	s.engine.SetAuthoritativeAgentResolver(func(*Task) (*agent.Planner, *agent.Worker) {
		return pl, wk
	})
	pl.SetLicenseCheck(func() bool { return true })
	wk.SetLicenseCheck(func() bool { return true })

	res := ctfCallSubmitFlag(t, s, tid, "flag{quiet}")
	if res.IsError || !strings.Contains(res.Flatten(), "立即停止") {
		t.Fatalf("submit result=%q", res.Flatten())
	}
	if task.lifecycleSnapshot().Status != "done" {
		t.Fatalf("task not terminal after accepted flag: %q", task.lifecycleSnapshot().Status)
	}

	runCtx, runCancel := context.WithCancel(context.Background())
	s.engine.Run(runCtx, task)
	time.Sleep(400 * time.Millisecond)
	runCancel()
	s.engine.StopTask(task.ID)

	if got := atomic.LoadInt64(&calls); got != 0 {
		t.Fatalf("LLM calls after accepted flag=%d, want 0", got)
	}
	node, err := task.Store.GetNode(intentID)
	if err != nil || node == nil {
		t.Fatalf("intent node: %v", err)
	}
	if node.State != "open" {
		t.Fatalf("intent state=%q, want open (worker must not claim after flag stop)", node.State)
	}
	if round, ok := s.engine.plannerRound.Load(task.ID); ok && round.(int) > 0 {
		t.Fatalf("planner rounds after flag stop=%v", round)
	}
}

func TestCTFNoExpectedFlagEndToEndVerifyFlow(t *testing.T) {
	s, m, token := newCTFTestServer(t)
	h := s.Handler()

	// 1) Create a ready challenge with NO expected flag.
	code, body := ctfTestDo(t, h, token, http.MethodPost, "/api/ctf/challenges", map[string]any{
		"title": "no flag e2e", "description": "first-seen challenge", "category": "misc", "state": "ready",
	})
	if code != http.StatusCreated {
		t.Fatalf("create no-flag challenge status=%d body=%s", code, body)
	}
	created := ctfJSONMap(t, body)
	cid := int64(created["id"].(float64))
	ctfRegisterChallengeCleanup(t, m, cid)
	if created["flag_configured"] != false {
		t.Fatalf("flag_configured=%v, want false", created["flag_configured"])
	}

	// 2) Start an attempt (must not be blocked by missing expected flag).
	code, body = ctfTestDo(t, h, token, http.MethodPost, fmt.Sprintf("/api/ctf/challenges/%d/attempts", cid), nil)
	if code != http.StatusCreated {
		t.Fatalf("start attempt status=%d body=%s", code, body)
	}
	started := ctfJSONMap(t, body)
	taskID, _ := started["task_id"].(string)
	if taskID == "" {
		t.Fatalf("start response missing task_id: %s", body)
	}
	tid, _ := strconv.ParseInt(taskID, 10, 64)
	// A second non-terminal attempt for the same challenge (legacy overlap) must
	// be stopped once the challenge is solved by operator confirmation.
	other := ctfTestAttemptTask(t, m, cid, 2)
	if err := m.SetTaskStatus(other.ID, "running"); err != nil {
		t.Fatal(err)
	}

	// 3) submit_flag without expected flags → unverified; task keeps running.
	res := ctfCallSubmitFlag(t, s, tid, "flag{manual-verify}")
	if res.IsError || !strings.Contains(res.Flatten(), "unverified") {
		t.Fatalf("submit_flag result=%q isErr=%v", res.Flatten(), res.IsError)
	}
	live, ok := m.Task(taskID)
	if !ok {
		t.Fatalf("task %s missing from manager", taskID)
	}
	if isTerminalStatus(live.lifecycleSnapshot().Status) {
		t.Fatalf("unverified submission stopped the task: %q", live.lifecycleSnapshot().Status)
	}
	if live.lifecycleSnapshot().TerminalReason != "" {
		t.Fatalf("unverified submission set terminal_reason=%q", live.lifecycleSnapshot().TerminalReason)
	}

	// 4) Submission list exposes the unverified row + value for the UI.
	code, body = ctfTestDo(t, h, token, http.MethodGet, fmt.Sprintf("/api/ctf/challenges/%d/submissions", cid), nil)
	if code != http.StatusOK {
		t.Fatalf("list submissions status=%d body=%s", code, body)
	}
	subsResp := ctfJSONMap(t, body)
	items, _ := subsResp["submissions"].([]any)
	if len(items) != 1 {
		t.Fatalf("submissions=%s", body)
	}
	sub := items[0].(map[string]any)
	if sub["verdict"] != db.CTFSubmissionVerdictUnverified || sub["value"] != "flag{manual-verify}" {
		t.Fatalf("unexpected unverified submission: %v", sub)
	}
	sid := int64(sub["id"].(float64))

	// 5) Operator verify → accepted → solved_at → task done → other attempt stopped.
	code, body = ctfTestDo(t, h, token, http.MethodPost,
		fmt.Sprintf("/api/ctf/challenges/%d/submissions/%d/verify", cid, sid), nil)
	if code != http.StatusOK {
		t.Fatalf("verify status=%d body=%s", code, body)
	}
	verifyResp := ctfJSONMap(t, body)
	if verifyResp["challenge_solved"] != true || verifyResp["task_stopped"] != true {
		t.Fatalf("verify response=%s", body)
	}

	if snap := live.lifecycleSnapshot(); snap.Status != "done" || snap.TerminalReason != db.CTFTerminalReasonFlagAccepted {
		t.Fatalf("task after verify status=%q reason=%q", snap.Status, snap.TerminalReason)
	}
	persisted, err := m.pg.GetTask(tid)
	if err != nil || persisted == nil || persisted.Status != "done" ||
		persisted.TerminalReason != db.CTFTerminalReasonFlagAccepted {
		t.Fatalf("persisted task after verify=%+v err=%v", persisted, err)
	}
	otherSnap := other.lifecycleSnapshot()
	if otherSnap.Status != "failed" || otherSnap.TerminalReason != db.CTFTerminalReasonChallengeSolved {
		t.Fatalf("other attempt after verify status=%q reason=%q", otherSnap.Status, otherSnap.TerminalReason)
	}
	chAfter, err := m.pg.GetCTFChallenge(context.Background(), cid)
	if err != nil || chAfter == nil {
		t.Fatal(err)
	}
	if chAfter.SolvedAt == nil || chAfter.Status != db.CTFStatusSolved || chAfter.AcceptedFlagCount != 1 {
		t.Fatalf("challenge after verify solved_at=%v status=%q got=%d", chAfter.SolvedAt, chAfter.Status, chAfter.AcceptedFlagCount)
	}
}

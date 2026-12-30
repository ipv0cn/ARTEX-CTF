package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

func ctfAttemptStart(t *testing.T, s *Server, token string, challengeID int64) (int, map[string]any, []byte) {
	t.Helper()
	code, body := ctfTestDo(t, s.Handler(), token, http.MethodPost, fmt.Sprintf("/api/ctf/challenges/%d/attempts", challengeID), nil)
	out := map[string]any{}
	_ = json.Unmarshal(body, &out)
	return code, out, body
}

func TestCTFAttemptOneActiveStopRetry(t *testing.T) {
	s, m, token := newCTFTestServer(t)
	h := s.Handler()
	ch := ctfTestCreateChallenge(t, m, "attempt lifecycle", "web", []string{"flag{attempt}"}, 1)

	code, created, body := ctfAttemptStart(t, s, token, ch.ID)
	if code != http.StatusCreated {
		t.Fatalf("start status=%d body=%s", code, body)
	}
	taskID, _ := created["task_id"].(string)
	if taskID == "" {
		t.Fatalf("start response missing task_id: %s", body)
	}
	if got := int(created["attempt_no"].(float64)); got != 1 {
		t.Fatalf("attempt_no=%d, want 1", got)
	}
	if created["status"] == "" {
		t.Fatalf("start response missing status: %s", body)
	}
	if _, ok := m.Task(taskID); !ok {
		t.Fatalf("task %s not registered in manager", taskID)
	}

	// The seeded goal exists exactly once — startTaskEngine must NOT run the
	// goals LLM (which would add a second goal node).
	task, _ := m.Task(taskID)
	deadline := time.Now().Add(2 * time.Second)
	for {
		goals, err := task.Store.ListByKind(db.KindGoal, 10)
		if err != nil {
			t.Fatalf("list goals: %v", err)
		}
		if len(goals) != 1 {
			t.Fatalf("goal count=%d, want exactly 1 (goals LLM must be skipped)", len(goals))
		}
		if !strings.Contains(string(goals[0].Payload), "提交本题 flag") {
			t.Fatalf("seeded goal payload=%s", goals[0].Payload)
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	// The seeded goal must descend from the origin fact via spawns.
	goals, _ := task.Store.ListByKind(db.KindGoal, 10)
	if origin, err := task.Store.OriginFactID(); err == nil && origin > 0 {
		edges, _ := task.Store.Edges(1000)
		found := false
		for _, e := range edges {
			if e.From == origin && e.To == goals[0].ID && e.Rel == db.RelSpawns {
				found = true
			}
		}
		if !found {
			t.Fatalf("seeded goal is not linked from origin via %s", db.RelSpawns)
		}
	}

	// Second start hits the active attempt: 409 + active_task_id, no new task.
	code, conflict, body := ctfAttemptStart(t, s, token, ch.ID)
	if code != http.StatusConflict {
		t.Fatalf("second start status=%d body=%s", code, body)
	}
	if conflict["active_task_id"] != taskID {
		t.Fatalf("conflict active_task_id=%v, want %s", conflict["active_task_id"], taskID)
	}
	chAfter, _ := m.pg.GetCTFChallenge(context.Background(), ch.ID)
	if chAfter.AttemptsCount != 1 {
		t.Fatalf("attempts_count=%d, want 1", chAfter.AttemptsCount)
	}

	// Attempt history endpoint returns the attempt.
	code, body = ctfTestDo(t, h, token, http.MethodGet, fmt.Sprintf("/api/ctf/challenges/%d/attempts", ch.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("list attempts status=%d body=%s", code, body)
	}
	attemptsResp := map[string]any{}
	_ = json.Unmarshal(body, &attemptsResp)
	items, _ := attemptsResp["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("attempts items=%v", attemptsResp)
	}

	// Stop through the existing task control endpoint.
	code, body = ctfTestDo(t, h, token, http.MethodPost, "/api/tasks/"+taskID+"/control", map[string]any{"action": "stop"})
	if code != http.StatusOK {
		t.Fatalf("stop status=%d body=%s", code, body)
	}
	if !strings.Contains(string(body), "user_stop") {
		t.Fatalf("stop response missing terminal_reason: %s", body)
	}
	code, body = ctfTestDo(t, h, token, http.MethodGet, "/api/tasks/"+taskID, nil)
	if code != http.StatusOK {
		t.Fatalf("get task status=%d body=%s", code, body)
	}
	taskDTO := map[string]any{}
	_ = json.Unmarshal(body, &taskDTO)
	if taskDTO["status"] != "failed" || taskDTO["terminal_reason"] != "user_stop" {
		t.Fatalf("stopped task DTO status=%v terminal_reason=%v", taskDTO["status"], taskDTO["terminal_reason"])
	}
	// Stop is a terminal action — repeating it conflicts.
	code, _ = ctfTestDo(t, h, token, http.MethodPost, "/api/tasks/"+taskID+"/control", map[string]any{"action": "stop"})
	if code != http.StatusConflict {
		t.Fatalf("repeat stop status=%d, want 409", code)
	}
	detail, _ := m.pg.GetCTFChallenge(context.Background(), ch.ID)
	if detail.Status != db.CTFStatusStopped || detail.SolvedAt != nil {
		t.Fatalf("challenge status=%q solved_at=%v, want stopped/unsolved", detail.Status, detail.SolvedAt)
	}

	// Retry creates attempt #2 with a new task; history is kept.
	code, retried, body := ctfAttemptStart(t, s, token, ch.ID)
	if code != http.StatusCreated {
		t.Fatalf("retry status=%d body=%s", code, body)
	}
	retryID, _ := retried["task_id"].(string)
	if retryID == "" || retryID == taskID {
		t.Fatalf("retry task_id=%q, want a new task", retryID)
	}
	if got := int(retried["attempt_no"].(float64)); got != 2 {
		t.Fatalf("retry attempt_no=%d, want 2", got)
	}
	code, body = ctfTestDo(t, h, token, http.MethodGet, fmt.Sprintf("/api/ctf/challenges/%d/attempts", ch.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("list attempts after retry status=%d", code)
	}
	attemptsResp = map[string]any{}
	_ = json.Unmarshal(body, &attemptsResp)
	items, _ = attemptsResp["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("attempt history items=%d, want 2", len(items))
	}
	code, body = ctfTestDo(t, h, token, http.MethodPost,
		fmt.Sprintf("/api/ctf/challenges/%d/attempts/%s/stop", ch.ID, retryID), nil)
	if code != http.StatusOK {
		t.Fatalf("stop retry via challenge route status=%d body=%s", code, body)
	}
	if !strings.Contains(string(body), "user_stop") {
		t.Fatalf("challenge stop response missing terminal_reason: %s", body)
	}

	// Solved challenges refuse new attempts.
	if _, err := m.pg.MarkCTFChallengeSolved(context.Background(), ch.ID); err != nil {
		t.Fatal(err)
	}
	code, solvedResp, body := ctfAttemptStart(t, s, token, ch.ID)
	if code != http.StatusConflict {
		t.Fatalf("start after solved status=%d body=%s", code, body)
	}
	if solvedResp["solved"] != true {
		t.Fatalf("solved conflict missing solved flag: %s", body)
	}

	// Draft challenges cannot start.
	draft, err := m.pg.CreateCTFChallenge(context.Background(), db.CTFChallenge{Title: "draft attempt", Category: "misc", State: db.CTFChallengeStateDraft})
	if err != nil {
		t.Fatal(err)
	}
	ctfRegisterChallengeCleanup(t, m, draft.ID)
	code, _, body = ctfAttemptStart(t, s, token, draft.ID)
	if code != http.StatusConflict {
		t.Fatalf("start draft status=%d body=%s", code, body)
	}
}

func TestCTFAttemptConcurrentOneActive(t *testing.T) {
	s, m, token := newCTFTestServer(t)
	ch := ctfTestCreateChallenge(t, m, "concurrent attempt", "pwn", []string{"flag{race}"}, 1)
	h := s.Handler()

	const n = 6
	type result struct {
		code int
		body []byte
	}
	results := make([]result, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			code, body := ctfTestDo(t, h, token, http.MethodPost, fmt.Sprintf("/api/ctf/challenges/%d/attempts", ch.ID), nil)
			results[i] = result{code: code, body: body}
		}(i)
	}
	close(start)
	wg.Wait()

	createdCount := 0
	winner := ""
	for _, r := range results {
		out := map[string]any{}
		_ = json.Unmarshal(r.body, &out)
		switch r.code {
		case http.StatusCreated:
			createdCount++
			winner, _ = out["task_id"].(string)
		case http.StatusConflict:
			if out["active_task_id"] == nil {
				t.Fatalf("409 response missing active_task_id: %s", r.body)
			}
		default:
			t.Fatalf("unexpected status=%d body=%s", r.code, r.body)
		}
	}
	if createdCount != 1 {
		t.Fatalf("created attempts=%d, want exactly 1", createdCount)
	}
	for _, r := range results {
		if r.code == http.StatusConflict {
			out := map[string]any{}
			_ = json.Unmarshal(r.body, &out)
			if out["active_task_id"] != winner {
				t.Fatalf("conflict active_task_id=%v, want %s", out["active_task_id"], winner)
			}
		}
	}
	chAfter, _ := m.pg.GetCTFChallenge(context.Background(), ch.ID)
	if chAfter.AttemptsCount != 1 {
		t.Fatalf("attempts_count=%d, want 1", chAfter.AttemptsCount)
	}
	if winner != "" {
		code, _ := ctfTestDo(t, h, token, http.MethodPost, "/api/tasks/"+winner+"/control", map[string]any{"action": "stop"})
		if code != http.StatusOK {
			t.Fatalf("cleanup stop status=%d", code)
		}
	}
}

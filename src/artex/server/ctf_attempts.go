package server

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
)

// ctfAttemptGoal is the single goal seeded for every CTF attempt. startTaskEngine
// sees it and skips the goals LLM decomposition.
const ctfAttemptGoal = "提交本题 flag"

// ctfAttemptAdvisoryLockBase namespaces the PostgreSQL advisory locks used to
// serialize attempt admission across server instances (key = base + challengeID).
const ctfAttemptAdvisoryLockBase int64 = 7337750000

// ctfChallengeLocks serializes attempt admission per challenge in this server
// process. Combined with the DB re-check inside the lock, two concurrent
// "start" requests produce exactly one attempt.
var ctfChallengeLocks sync.Map // int64 -> *sync.Mutex

func lockCTFChallenge(id int64) func() {
	v, _ := ctfChallengeLocks.LoadOrStore(id, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// lockCTFAttemptDB takes a session-level PostgreSQL advisory lock for one
// challenge on a dedicated connection. Other server processes block in
// pg_advisory_lock until this attempt's recheck + task creation finishes.
func (s *Server) lockCTFAttemptDB(ctx context.Context, cid int64) (func(), error) {
	if s == nil || s.m == nil || s.m.pg == nil {
		return func() {}, nil
	}
	conn, err := s.m.pg.Conn(ctx)
	if err != nil {
		return nil, err
	}
	key := ctfAttemptAdvisoryLockBase + cid
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, key); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return func() {
		_, _ = conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, key)
		_ = conn.Close()
	}, nil
}

// ctfAttemptTerminal reports whether a CTF attempt task is terminal and must
// never be revived (flag_accepted / user_stop / challenge_solved / timeout ...).
func ctfAttemptTerminal(t *Task) bool {
	if t == nil || t.ChallengeID == nil {
		return false
	}
	return isTerminalStatus(t.lifecycleSnapshot().Status)
}

func ctfAttemptDescription(ch *db.CTFChallenge, files []*db.CTFChallengeFile, filesDir string) string {
	if ch == nil {
		return ""
	}
	desc := strings.TrimSpace(ch.Description)
	if conn := strings.TrimSpace(ch.ConnectionInfo); conn != "" {
		if desc != "" {
			desc += "\n\n"
		}
		desc += "连接信息：\n" + conn
	}
	if len(files) > 0 {
		if desc != "" {
			desc += "\n\n"
		}
		desc += "题目附件（只读，可 Read/Bash 读取，不能修改）：\n"
		for _, f := range files {
			if f == nil {
				continue
			}
			if filesDir != "" {
				desc += fmt.Sprintf("- %s (%d bytes): %s\n", f.Filename, f.Size, filepath.Join(filesDir, f.Filename))
			} else {
				desc += fmt.Sprintf("- %s (%d bytes)\n", f.Filename, f.Size)
			}
		}
		desc = strings.TrimRight(desc, "\n")
	}
	if desc == "" {
		desc = ch.Title
	}
	return desc
}

func ctfAttemptSeedText(ch *db.CTFChallenge) string {
	if ch == nil {
		return ""
	}
	if conn := strings.TrimSpace(ch.ConnectionInfo); conn != "" {
		return conn
	}
	return ch.Title
}

// ctfStartAttempt handles POST /api/ctf/challenges/{id}/attempts.
func (s *Server) ctfStartAttempt(w http.ResponseWriter, r *http.Request) {
	cid, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	unlock := lockCTFChallenge(cid)
	defer unlock()
	// Cross-process serialization: a session-level PostgreSQL advisory lock per
	// challenge, held across the active-attempt recheck + task creation. The
	// in-process keyed mutex above only covers this server instance.
	ctx := r.Context()
	unlockDB, err := s.lockCTFAttemptDB(ctx, cid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "获取题目锁失败: "+err.Error())
		return
	}
	defer unlockDB()
	ch, err := s.m.pg.GetCTFChallenge(ctx, cid)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if ch == nil {
		writeErr(w, http.StatusNotFound, "challenge not found")
		return
	}
	if ch.State != db.CTFChallengeStateReady {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "题目当前状态为 " + ch.State + "，只有 ready 状态可以开始解题",
			"state": ch.State,
		})
		return
	}
	if ch.SolvedAt != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "题目已解出，不能开始新的尝试", "solved": true})
		return
	}
	if ch.MaxAttempts > 0 && ch.AttemptsCount >= ch.MaxAttempts {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "已达到最大尝试次数", "attempts_count": ch.AttemptsCount, "max_attempts": ch.MaxAttempts,
		})
		return
	}
	active, err := s.m.pg.ActiveCTFAttempt(ctx, cid)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if active != nil {
		id := strconv.FormatInt(active.ID, 10)
		st := ctfStatusFromDB(active.Status)
		if live, ok := s.m.Task(id); ok {
			st = s.resolvedTaskStatus(live)
		}
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "该题已有进行中的尝试", "active_task_id": id, "status": st, "attempt_no": active.AttemptNo,
		})
		return
	}

	attempts, err := s.m.pg.ListCTFAttempts(ctx, cid)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	nextAttempt := 1
	for _, at := range attempts {
		if at != nil && at.AttemptNo >= nextAttempt {
			nextAttempt = at.AttemptNo + 1
		}
	}

	coverageOff := false
	cidCopy := cid
	files, _ := s.m.pg.ListCTFChallengeFiles(ctx, cid)
	t, err := s.m.CreateTaskWithOptions(ctfAttemptDescription(ch, files, s.ctfChallengeFilesDir(cid)), ctfAttemptGoal, db.TaskCreateOptions{
		Name:            ch.Title,
		TimeoutSeconds:  ch.TimeoutSeconds,
		WorkerCount:     ch.WorkerCount,
		CoverageEnabled: &coverageOff,
		ChallengeID:     &cidCopy,
		AttemptNo:       nextAttempt,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "创建尝试失败: "+err.Error())
		return
	}

	// Seed the single "提交本题 flag" goal directly (no goals LLM call).
	goalID, gerr := t.Store.AddNode(db.KindGoal, map[string]any{"text": ctfAttemptGoal}, 0, "open", "system", nil)
	if gerr != nil {
		log.Printf("[ctf] task %s 写入预置 goal 失败: %v", t.ID, gerr)
	} else if origin, oerr := t.Store.OriginFactID(); oerr == nil && origin > 0 {
		if lerr := t.Store.Link(origin, db.RelSpawns, goalID); lerr != nil {
			log.Printf("[ctf] task %s 关联预置 goal 失败: %v", t.ID, lerr)
		}
	}
	s.ensureCTFTaskSandbox(t)

	s.launchTask(t, ctfAttemptSeedText(ch), false)
	status := s.resolvedTaskStatus(t)
	writeJSON(w, http.StatusCreated, map[string]any{
		"task_id": t.ID, "attempt_no": nextAttempt, "status": status,
		"challenge_id": cid, "task": taskDTO(t, status),
	})
}

// ctfStopAttempt handles POST /api/ctf/challenges/{id}/attempts/{taskID}/stop —
// the per-attempt stop alias for POST /api/tasks/{id}/control {action:"stop"}.
func (s *Server) ctfStopAttempt(w http.ResponseWriter, r *http.Request) {
	cid, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	taskID := strings.TrimSpace(r.PathValue("taskID"))
	tid, err := strconv.ParseInt(taskID, 10, 64)
	if err != nil || tid <= 0 {
		writeErr(w, http.StatusBadRequest, "非法 taskID")
		return
	}
	ctx := r.Context()
	ch, err := s.m.pg.GetCTFChallenge(ctx, cid)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if ch == nil {
		writeErr(w, http.StatusNotFound, "challenge not found")
		return
	}
	pt, err := s.m.pg.GetTask(tid)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if pt == nil || pt.ChallengeID == nil || *pt.ChallengeID != cid {
		writeErr(w, http.StatusNotFound, "attempt not found for this challenge")
		return
	}
	if !s.engine.StopAttempt(taskID, db.CTFTerminalReasonUserStop) {
		writeErr(w, http.StatusConflict, "尝试已结束，无法停止")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": taskID, "task_id": taskID, "challenge_id": cid,
		"status": "failed", "terminal_reason": db.CTFTerminalReasonUserStop,
	})
}

// ctfListAttempts handles GET /api/ctf/challenges/{id}/attempts.
func (s *Server) ctfListAttempts(w http.ResponseWriter, r *http.Request) {
	cid, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	ch, err := s.m.pg.GetCTFChallenge(ctx, cid)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if ch == nil {
		writeErr(w, http.StatusNotFound, "challenge not found")
		return
	}
	summary, err := s.ctfAttemptSummaries(ctx, cid)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"attempts": summary, "items": summary, "total": len(summary)})
}

func (s *Server) ctfAttemptSummaries(ctx context.Context, challengeID int64) ([]ctfAttemptSummaryDTO, error) {
	list, err := s.m.pg.ListCTFAttempts(ctx, challengeID)
	if err != nil {
		return nil, err
	}
	out := make([]ctfAttemptSummaryDTO, 0, len(list))
	for _, at := range list {
		if at == nil {
			continue
		}
		id := strconv.FormatInt(at.ID, 10)
		st := at.Status
		tr := at.TerminalReason
		if live, ok := s.m.Task(id); ok {
			st = s.resolvedTaskStatus(live)
			tr = live.lifecycleSnapshot().TerminalReason
		}
		st = ctfStatusFromDB(st)
		out = append(out, ctfAttemptSummaryDTO{
			TaskID: id, AttemptNo: at.AttemptNo, Status: st, WorkerCount: at.WorkerCount,
			StartedAt: at.FirstRunAt, CreatedAt: at.CreatedAt, CompletedAt: at.CompletedAt,
			TerminalReason: tr,
		})
	}
	return out, nil
}

// ensureCTFTaskSandbox wires the bwrap sandbox resolver (P6) onto a CTF
// attempt's planner/worker bundle. Best-effort: a nil sandbox leaves behavior
// unchanged and the P6 tools fail closed when sandbox is enabled but bwrap is
// unavailable.
func (s *Server) ensureCTFTaskSandbox(t *Task) {
	if s == nil || t == nil || t.ChallengeID == nil || s.m == nil || s.m.pg == nil {
		return
	}
	if _, ok := s.m.Task(t.ID); !ok {
		return
	}
	b := s.agentsForTask(t)
	if b == nil {
		return
	}
	s.applyCTFSandbox(t, b)
}

// applyCTFSandbox attaches the sandbox resolver for a challenge attempt to an
// already-built planner/worker bundle. agentsForTask calls it for every NEW
// bundle (challenge_id != nil), so a rebuild after an LLM profile save keeps the
// sandbox active. It never calls agentsForTask (no lock recursion).
func (s *Server) applyCTFSandbox(t *Task, b *taskAgentBundle) {
	if s == nil || t == nil || t.ChallengeID == nil || s.m == nil || s.m.pg == nil {
		return
	}
	if b == nil || b.wk == nil || b.pl == nil {
		return
	}
	sb := s.ctfSandboxForTask(t)
	if sb == nil {
		return
	}
	resolver := func(taskID int64) *agent.Sandbox {
		if strconv.FormatInt(taskID, 10) == t.ID {
			return sb
		}
		return nil
	}
	b.wk.SetSandbox(resolver)
	b.pl.SetSandbox(resolver)
	if b.main != nil {
		b.main.SetSandbox(resolver)
	}
	b.wk.SetCTFAttempt(func(taskID int64) bool { return strconv.FormatInt(taskID, 10) == t.ID })
}

// ctfSandboxForTask builds the sandbox for one CTF attempt. Any construction
// failure (challenge missing, dir error, ...) returns an active fail-closed
// sandbox — a CTF attempt never silently runs unsandboxed.
func (s *Server) ctfSandboxForTask(t *Task) *agent.Sandbox {
	if t == nil || t.ChallengeID == nil {
		return nil
	}
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if s.m != nil && s.m.pg != nil {
		if ch, err := s.m.pg.GetCTFChallenge(ctx, *t.ChallengeID); err == nil && ch != nil {
			if sb := s.newChallengeSandbox(t, ch); sb != nil {
				return sb
			}
		}
	}
	log.Printf("[ctf] task %s 无法构造有效沙箱（challenge=%d），已启用 fail-closed 沙箱", t.ID, *t.ChallengeID)
	return ctfFailClosedSandbox()
}

// ctfFailClosedSandbox is an active sandbox whose config is invalid on purpose:
// tool pre-hooks validate the challenge dir and block shell/file calls. No
// network and no WebFetch/WebSearch (AllowNetwork=false).
func ctfFailClosedSandbox() *agent.Sandbox {
	return agent.NewSandbox(agent.SandboxConfig{
		Enabled:           true,
		ChallengeFilesDir: "/__artex_ctf_sandbox_unavailable__",
		AllowNetwork:      false,
	})
}

func (s *Server) newChallengeSandbox(t *Task, ch *db.CTFChallenge) *agent.Sandbox {
	if s == nil || s.m == nil || s.m.dir == "" || t == nil || ch == nil {
		return nil
	}
	workDir := filepath.Join(s.m.dir, "tasks", t.ID, "challenge")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		log.Printf("[ctf] task %s 创建 attempt 工作目录失败: %v", t.ID, err)
		return nil
	}
	challengeFilesDir := s.ctfChallengeFilesDir(ch.ID)
	if fi, err := os.Stat(challengeFilesDir); err != nil || !fi.IsDir() {
		challengeFilesDir = ""
	}
	allowNetwork := ch.Type == db.CTFChallengeTypeRemote || ch.Type == db.CTFChallengeTypeMixed
	return agent.NewSandbox(agent.SandboxConfig{
		Enabled:           true,
		WorkDir:           workDir,
		ChallengeFilesDir: challengeFilesDir,
		AllowNetwork:      allowNetwork,
	})
}

// ctfStatusFromDB is a small helper for error responses that only know the
// persisted task row.
func ctfStatusFromDB(status string) string {
	if strings.TrimSpace(status) == "" {
		return "created"
	}
	return status
}

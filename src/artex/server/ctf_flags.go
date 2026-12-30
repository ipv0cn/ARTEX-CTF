package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/Autumn-27/artex/db"
)

type ctfAddFlagRequest struct {
	ExpectedFlag   json.RawMessage `json:"expected_flag"`
	ExpectedFlags  json.RawMessage `json:"expected_flags"`
	ExpectedSHA256 *string         `json:"expected_sha256"`
	Flag           json.RawMessage `json:"flag"`
	Flags          json.RawMessage `json:"flags"`
	Value          json.RawMessage `json:"value"`
	Values         json.RawMessage `json:"values"`
	Content        json.RawMessage `json:"content"`
	CaseSensitive  *bool           `json:"case_sensitive"`
	Required       *bool           `json:"required"`
}

// ctfAddChallengeFlag handles POST /api/ctf/challenges/{id}/flags.
func (s *Server) ctfAddChallengeFlag(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	ch, err := s.m.pg.GetCTFChallenge(ctx, id)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if ch == nil {
		writeErr(w, http.StatusNotFound, "challenge not found")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req ctfAddFlagRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	items, _, err := ctfParseFlagFields(req.Flags, req.ExpectedFlags, req.ExpectedFlag, req.Flag, req.Value, req.Values, req.Content)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if req.ExpectedSHA256 != nil {
		items = append(items, ctfFlagInput{ExpectedSHA256: *req.ExpectedSHA256})
	}
	items = ctfApplyCaseSensitive(items, req.CaseSensitive)
	if req.Required != nil {
		for i := range items {
			if items[i].Required == nil {
				v := *req.Required
				items[i].Required = &v
			}
		}
	}
	inputs, err := ctfResolveFlagInputs(items)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if len(inputs) == 0 {
		writeErr(w, http.StatusBadRequest, "缺少 flag（expected_flag / expected_sha256）")
		return
	}
	for _, in := range inputs {
		if _, err := s.m.pg.AddCTFChallengeFlag(ctx, id, in); err != nil {
			if errors.Is(err, db.ErrCTFFlagConflict) {
				continue // already configured — adding is idempotent
			}
			writeCTFError(w, err)
			return
		}
	}
	refreshed, err := s.m.pg.GetCTFChallenge(ctx, id)
	if err != nil || refreshed == nil {
		if err == nil {
			err = db.ErrCTFChallengeNotFound
		}
		writeCTFError(w, err)
		return
	}
	// flag_logic=all: adding an expected flag raises required to the new total.
	if refreshed.FlagLogic == db.CTFFlagLogicAll && refreshed.ExpectedFlagCount > 0 &&
		refreshed.RequiredFlagCount != refreshed.ExpectedFlagCount {
		reqCount := refreshed.ExpectedFlagCount
		if updated, uerr := s.m.pg.UpdateCTFChallenge(ctx, id, db.CTFChallengePatch{RequiredFlagCount: &reqCount}); uerr == nil && updated != nil {
			refreshed = updated
		}
	}
	dto, err := s.ctfChallengeDTO(ctx, refreshed, false)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

// ctfListSubmissions handles GET /api/ctf/challenges/{id}/submissions.
func (s *Server) ctfListSubmissions(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	ch, err := s.m.pg.GetCTFChallenge(ctx, id)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if ch == nil {
		writeErr(w, http.StatusNotFound, "challenge not found")
		return
	}
	subs, err := s.m.pg.ListCTFFlagSubmissions(ctx, id)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"submissions": subs, "items": subs})
}

// ctfVerifySubmission handles POST .../submissions/{sid}/verify — the operator
// confirmation path for an unverified submission. It goes through the same
// hard-stop function as submit_flag.
func (s *Server) ctfVerifySubmission(w http.ResponseWriter, r *http.Request) {
	cid, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	sid, err := pathID(r, "sid")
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
	sub, requiredReached, challengeSolved, err := s.m.pg.VerifyCTFSubmission(ctx, cid, sid, "operator")
	if err != nil {
		writeCTFError(w, err)
		return
	}
	taskStopped, stoppedAttempts := s.ctfFinishSolvedChallenge(ctx, cid, sub.TaskID, requiredReached, challengeSolved)
	resp := map[string]any{
		"submission": sub, "required_reached": requiredReached, "challenge_solved": challengeSolved,
		"task_stopped": taskStopped, "stopped_attempts": stoppedAttempts,
	}
	if refreshed, err := s.m.pg.GetCTFChallenge(ctx, cid); err == nil && refreshed != nil {
		if dto, derr := s.ctfChallengeDTO(ctx, refreshed, true); derr == nil {
			resp["challenge"] = dto
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// ctfFinishSolvedChallenge runs the shared hard-stop once a submission resolved
// the challenge: complete the submitting task (if still alive) and stop the
// other active attempts for the same challenge. It is safe to call repeatedly.
func (s *Server) ctfFinishSolvedChallenge(ctx context.Context, challengeID int64, taskID string, requiredReached, challengeSolved bool) (bool, []string) {
	if !requiredReached {
		return false, nil
	}
	ch, err := s.m.pg.GetCTFChallenge(ctx, challengeID)
	if err != nil || ch == nil || ch.SolvedAt == nil {
		log.Printf("[ctf] challenge %d 达到 required 但未标记 solved，跳过收尾", challengeID)
		return false, nil
	}
	taskStopped := false
	if taskID != "" {
		if tid, err := strconv.ParseInt(taskID, 10, 64); err == nil && tid > 0 {
			if pt, err := s.m.pg.GetTask(tid); err == nil && pt != nil && pt.ChallengeID != nil && *pt.ChallengeID == challengeID {
				taskStopped = s.engine.CompleteTaskOnFlag(taskID)
			}
		}
	}
	others := s.stopOtherAttempts(ctx, challengeID, taskID, db.CTFTerminalReasonChallengeSolved)
	return taskStopped, others
}

// stopOtherAttempts stops every non-terminal attempt of a challenge except
// excludeTaskID. Each stop is a guarded terminal transition, so concurrent
// calls are idempotent.
func (s *Server) stopOtherAttempts(ctx context.Context, challengeID int64, excludeTaskID, reason string) []string {
	attempts, err := s.m.pg.ListCTFAttempts(ctx, challengeID)
	if err != nil {
		log.Printf("[ctf] 查询 challenge %d 的尝试列表失败: %v", challengeID, err)
		return nil
	}
	stopped := []string{}
	seen := map[string]bool{}
	for _, at := range attempts {
		if at == nil {
			continue
		}
		id := strconv.FormatInt(at.ID, 10)
		if id == excludeTaskID || seen[id] {
			continue
		}
		seen[id] = true
		if db.IsTerminal(at.Status) {
			continue
		}
		if s.engine.StopAttempt(id, reason) {
			stopped = append(stopped, id)
		}
	}
	return stopped
}

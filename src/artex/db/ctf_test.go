package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func ctfTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(testDSN(t))
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func ctfTestTitle(t *testing.T) string {
	t.Helper()
	return "ctf-test-" + strings.ReplaceAll(t.Name(), "/", "-") + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)
}

// ctfCleanupChallenge removes the challenge after its attempts. Tasks first so
// the challenge delete does not leave orphan SET NULL attempts behind.
func ctfCleanupChallenge(t *testing.T, d *DB, challengeID int64) {
	t.Helper()
	t.Cleanup(func() {
		rows, err := d.Query("SELECT id FROM tasks WHERE challenge_id=$1", challengeID)
		if err == nil {
			var taskIDs []int64
			for rows.Next() {
				var id int64
				if rows.Scan(&id) == nil {
					taskIDs = append(taskIDs, id)
				}
			}
			rows.Close()
			for _, id := range taskIDs {
				_ = d.DeleteTask(id)
			}
		}
		_, _ = d.Exec("DELETE FROM ctf_challenges WHERE id=$1", challengeID)
	})
}

func TestCTFSchemaIdempotentAndChallengeCRUD(t *testing.T) {
	ctx := context.Background()
	d := ctfTestDB(t)

	for _, table := range []string{"ctf_challenges", "ctf_challenge_files", "ctf_challenge_flags", "ctf_flag_submissions"} {
		var exists bool
		if err := d.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
			t.Fatalf("check table %s: %v", table, err)
		}
		if !exists {
			t.Fatalf("table %s missing after schema apply", table)
		}
	}
	var cols int
	if err := d.QueryRowContext(ctx, "SELECT count(*) FROM information_schema.columns WHERE table_name='tasks' AND column_name = ANY($1::text[])", []string{"challenge_id", "attempt_no", "terminal_reason"}).Scan(&cols); err != nil {
		t.Fatalf("check tasks columns: %v", err)
	}
	if cols != 3 {
		t.Fatalf("tasks CTF columns = %d, want 3", cols)
	}
	// schema.sql is executed on every startup; re-applying it must be a no-op.
	for i := 0; i < 2; i++ {
		if _, err := d.ExecContext(ctx, schemaSQL); err != nil {
			t.Fatalf("schema apply #%d: %v", i+1, err)
		}
	}

	title := ctfTestTitle(t)
	ch, err := d.CreateCTFChallenge(ctx, CTFChallenge{
		Title:       title,
		Description: "desc",
		Category:    "Web",
		Points:      100,
		State:       CTFChallengeStateReady,
		Tags:        json.RawMessage("[\"sqli\"]"),
		Targets:     json.RawMessage("[{\"kind\":\"url\",\"value\":\"http://example.test\"}]"),
		Metadata:    json.RawMessage("{\"source\":\"unit\"}"),
	})
	if err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	ctfCleanupChallenge(t, d, ch.ID)
	if ch.ID <= 0 || ch.Category != "web" || ch.Type != CTFChallengeTypeAttachment ||
		ch.FlagLogic != CTFFlagLogicAny || ch.RequiredFlagCount != 1 ||
		ch.SourceFormat != "manual" || ch.Status != CTFStatusUnsolved ||
		ch.AttemptsCount != 0 || ch.FlagConfigured || ch.SolvedAt != nil {
		t.Fatalf("unexpected created challenge: %+v", ch)
	}
	var tags []string
	if err := json.Unmarshal(ch.Tags, &tags); err != nil || len(tags) != 1 || tags[0] != "sqli" {
		t.Fatalf("tags roundtrip: %s err=%v", string(ch.Tags), err)
	}
	var metadata map[string]string
	if err := json.Unmarshal(ch.Metadata, &metadata); err != nil || metadata["source"] != "unit" {
		t.Fatalf("metadata roundtrip: %s err=%v", string(ch.Metadata), err)
	}

	got, err := d.GetCTFChallenge(ctx, ch.ID)
	if err != nil || got == nil || got.Title != title || got.Description != "desc" || got.Points != 100 {
		t.Fatalf("get challenge: %+v err=%v", got, err)
	}

	newTitle := title + "-updated"
	newPoints := 200
	newRequired := 2
	updated, err := d.UpdateCTFChallenge(ctx, ch.ID, CTFChallengePatch{
		Title:             &newTitle,
		Points:            &newPoints,
		RequiredFlagCount: &newRequired,
		Tags:              json.RawMessage("[\"web\",\"easy\"]"),
	})
	if err != nil {
		t.Fatalf("update challenge: %v", err)
	}
	if updated.Title != newTitle || updated.Points != newPoints || updated.RequiredFlagCount != newRequired {
		t.Fatalf("update did not persist: %+v", updated)
	}
	var updatedTags []string
	if err := json.Unmarshal(updated.Tags, &updatedTags); err != nil || len(updatedTags) != 2 {
		t.Fatalf("updated tags: %s err=%v", string(updated.Tags), err)
	}

	unsolved := false
	list, total, err := d.ListCTFChallenges(ctx, CTFChallengeFilter{
		Query: newTitle, Category: "WEB", State: CTFChallengeStateReady,
		Status: CTFStatusUnsolved, Solved: &unsolved,
	})
	if err != nil {
		t.Fatalf("list challenges: %v", err)
	}
	if total != 1 || len(list) != 1 || list[0].ID != ch.ID {
		t.Fatalf("list filter total=%d len=%d", total, len(list))
	}
	if _, total, err := d.ListCTFChallenges(ctx, CTFChallengeFilter{Query: newTitle, Status: CTFStatusDraft}); err != nil || total != 0 {
		t.Fatalf("draft status filter total=%d err=%v", total, err)
	}
	if _, total, err := d.ListCTFChallenges(ctx, CTFChallengeFilter{Query: newTitle, Status: CTFStatusSolved}); err != nil || total != 0 {
		t.Fatalf("solved status filter total=%d err=%v", total, err)
	}
	if _, _, err := d.ListCTFChallenges(ctx, CTFChallengeFilter{Status: "bogus-status"}); !errors.Is(err, ErrCTFChallengeInvalid) {
		t.Fatalf("unknown status should be invalid, err=%v", err)
	}

	prefix := title + "-page"
	var pageIDs []int64
	for i := 0; i < 3; i++ {
		p, err := d.CreateCTFChallenge(ctx, CTFChallenge{Title: prefix + "-" + strconv.Itoa(i)})
		if err != nil {
			t.Fatalf("create pagination challenge: %v", err)
		}
		ctfCleanupChallenge(t, d, p.ID)
		pageIDs = append(pageIDs, p.ID)
	}
	page, total, err := d.ListCTFChallenges(ctx, CTFChallengeFilter{Query: prefix, Limit: 2})
	if err != nil {
		t.Fatalf("list paginated: %v", err)
	}
	if total != 3 || len(page) != 2 {
		t.Fatalf("pagination total=%d len=%d", total, len(page))
	}
	page2, total, err := d.ListCTFChallenges(ctx, CTFChallengeFilter{Query: prefix, Limit: 2, Offset: 2})
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if total != 3 || len(page2) != 1 {
		t.Fatalf("pagination page2 total=%d len=%d", total, len(page2))
	}

	archived, err := d.ArchiveCTFChallenge(ctx, ch.ID)
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if archived.State != CTFChallengeStateArchived || archived.Status != CTFStatusArchived {
		t.Fatalf("archived row: %+v", archived)
	}
	if err := d.DeleteDraftCTFChallenge(ctx, ch.ID); !errors.Is(err, ErrCTFChallengeNotDraft) {
		t.Fatalf("delete archived should fail with not-draft, got %v", err)
	}

	draft, err := d.CreateCTFChallenge(ctx, CTFChallenge{Title: title + "-draft"})
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if draft.State != CTFChallengeStateDraft || draft.Status != CTFStatusDraft {
		t.Fatalf("draft defaults: %+v", draft)
	}
	if err := d.DeleteDraftCTFChallenge(ctx, draft.ID); err != nil {
		t.Fatalf("delete draft: %v", err)
	}
	if got, err := d.GetCTFChallenge(ctx, draft.ID); err != nil || got != nil {
		t.Fatalf("deleted draft still present: %+v err=%v", got, err)
	}
	if err := d.DeleteDraftCTFChallenge(ctx, draft.ID); !errors.Is(err, ErrCTFChallengeNotFound) {
		t.Fatalf("delete missing draft err=%v", err)
	}
	if _, err := d.UpdateCTFChallenge(ctx, draft.ID, CTFChallengePatch{Title: &newTitle}); !errors.Is(err, ErrCTFChallengeNotFound) {
		t.Fatalf("update missing err=%v", err)
	}
	if got, err := d.GetCTFChallenge(ctx, draft.ID); err != nil || got != nil {
		t.Fatalf("get missing challenge: %+v err=%v", got, err)
	}

	_ = pageIDs
}

func TestCTFChallengeFilesAndFlags(t *testing.T) {
	ctx := context.Background()
	d := ctfTestDB(t)
	title := ctfTestTitle(t)
	ch, err := d.CreateCTFChallenge(ctx, CTFChallenge{Title: title, State: CTFChallengeStateReady})
	if err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	ctfCleanupChallenge(t, d, ch.ID)

	file, err := d.AddCTFChallengeFile(ctx, &CTFChallengeFile{
		ChallengeID: ch.ID,
		Filename:    "dist.zip",
		Size:        1234,
		SHA256:      strings.Repeat("A", 64),
		StoragePath: "/tmp/ctf/dist.zip",
		Mime:        "application/zip",
	})
	if err != nil {
		t.Fatalf("add file: %v", err)
	}
	if file.ID <= 0 || file.Filename != "dist.zip" || file.SHA256 != strings.Repeat("a", 64) || file.Size != 1234 {
		t.Fatalf("unexpected file: %+v", file)
	}
	if _, err := d.AddCTFChallengeFile(ctx, &CTFChallengeFile{ChallengeID: ch.ID, Filename: "dist.zip"}); !errors.Is(err, ErrCTFChallengeFileConflict) {
		t.Fatalf("duplicate filename err=%v", err)
	}
	if _, err := d.AddCTFChallengeFile(ctx, &CTFChallengeFile{ChallengeID: ch.ID, Filename: "../escape"}); !errors.Is(err, ErrCTFChallengeFileInvalid) {
		t.Fatalf("path filename should be rejected, err=%v", err)
	}
	if _, err := d.AddCTFChallengeFile(ctx, &CTFChallengeFile{ChallengeID: 1 << 62, Filename: "x.bin"}); !errors.Is(err, ErrCTFChallengeNotFound) {
		t.Fatalf("file for missing challenge err=%v", err)
	}
	files, err := d.ListCTFChallengeFiles(ctx, ch.ID)
	if err != nil || len(files) != 1 || files[0].ID != file.ID {
		t.Fatalf("list files len=%d err=%v", len(files), err)
	}

	flag1, err := d.AddCTFChallengeFlag(ctx, ch.ID, CTFChallengeFlagInput{
		ExpectedSHA256: HashCTFFlagValue("flag{one}", true),
	})
	if err != nil {
		t.Fatalf("add flag1: %v", err)
	}
	if !flag1.CaseSensitive || !flag1.Required || flag1.Kind != CTFFlagKindStatic {
		t.Fatalf("flag1 defaults: %+v", flag1)
	}
	if _, err := d.AddCTFChallengeFlag(ctx, ch.ID, CTFChallengeFlagInput{
		ExpectedSHA256: HashCTFFlagValue("flag{one}", true),
	}); !errors.Is(err, ErrCTFFlagConflict) {
		t.Fatalf("duplicate flag err=%v", err)
	}
	if _, err := d.AddCTFChallengeFlag(ctx, ch.ID, CTFChallengeFlagInput{ExpectedSHA256: "not-a-hash"}); !errors.Is(err, ErrCTFFlagInvalid) {
		t.Fatalf("invalid hash err=%v", err)
	}
	if _, err := d.AddCTFChallengeFlag(ctx, 1<<62, CTFChallengeFlagInput{ExpectedSHA256: HashCTFFlagValue("flag{x}", true)}); !errors.Is(err, ErrCTFChallengeNotFound) {
		t.Fatalf("flag for missing challenge err=%v", err)
	}
	insensitive := false
	flag2, err := d.AddCTFChallengeFlag(ctx, ch.ID, CTFChallengeFlagInput{
		ExpectedSHA256: HashCTFFlagValue("flag{two}", false),
		CaseSensitive:  &insensitive,
	})
	if err != nil {
		t.Fatalf("add flag2: %v", err)
	}
	if flag2.CaseSensitive || !flag2.Required {
		t.Fatalf("flag2 overrides not applied: %+v", flag2)
	}
	flags, err := d.ListCTFChallengeFlags(ctx, ch.ID)
	if err != nil || len(flags) != 2 {
		t.Fatalf("list flags len=%d err=%v", len(flags), err)
	}
	got, err := d.GetCTFChallenge(ctx, ch.ID)
	if err != nil || got == nil || got.ExpectedFlagCount != 2 || !got.FlagConfigured {
		t.Fatalf("challenge flag counters: %+v err=%v", got, err)
	}
}

func TestCTFSubmitFlagVerdictsAndSolved(t *testing.T) {
	ctx := context.Background()
	d := ctfTestDB(t)
	title := ctfTestTitle(t)
	ch, err := d.CreateCTFChallenge(ctx, CTFChallenge{Title: title, State: CTFChallengeStateReady})
	if err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	ctfCleanupChallenge(t, d, ch.ID)
	expectedHash := HashCTFFlagValue("flag{test}", true)
	if _, err := d.AddCTFChallengeFlag(ctx, ch.ID, CTFChallengeFlagInput{ExpectedSHA256: expectedHash}); err != nil {
		t.Fatalf("add flag: %v", err)
	}

	sub, verdict, requiredReached, challengeSolved, err := d.SubmitCTFFlag(ctx, ch.ID, "task-1", "nope", "worker")
	if err != nil {
		t.Fatalf("submit rejected: %v", err)
	}
	if verdict != CTFSubmissionVerdictRejected || requiredReached || challengeSolved {
		t.Fatalf("rejected verdict=%s required=%v solved=%v", verdict, requiredReached, challengeSolved)
	}
	if sub.Value != "" || sub.ValueSHA256 != HashCTFFlagValue("nope", true) || sub.TaskID != "task-1" {
		t.Fatalf("rejected submission stored unexpectedly: %+v", sub)
	}
	dup, verdict, _, _, err := d.SubmitCTFFlag(ctx, ch.ID, "task-1", "nope", "worker")
	if err != nil {
		t.Fatalf("submit duplicate rejected: %v", err)
	}
	if dup.ID != sub.ID || verdict != CTFSubmissionVerdictRejected {
		t.Fatalf("duplicate rejected not deduped: id %d vs %d verdict=%s", dup.ID, sub.ID, verdict)
	}

	accepted, verdict, requiredReached, challengeSolved, err := d.SubmitCTFFlag(ctx, ch.ID, "task-1", "  flag{test}  ", "worker")
	if err != nil {
		t.Fatalf("submit accepted: %v", err)
	}
	if verdict != CTFSubmissionVerdictAccepted || !requiredReached || !challengeSolved {
		t.Fatalf("accepted verdict=%s required=%v solved=%v", verdict, requiredReached, challengeSolved)
	}
	if accepted.Value != "flag{test}" || accepted.ValueSHA256 != expectedHash {
		t.Fatalf("accepted submission: %+v", accepted)
	}
	got, err := d.GetCTFChallenge(ctx, ch.ID)
	if err != nil || got == nil || got.SolvedAt == nil || got.Status != CTFStatusSolved {
		t.Fatalf("challenge should be solved: %+v err=%v", got, err)
	}
	if got.AcceptedFlagCount != 1 || got.ExpectedFlagCount != 1 || !got.FlagConfigured {
		t.Fatalf("challenge counters: %+v", got)
	}

	dupAccepted, verdict, requiredReached, challengeSolved, err := d.SubmitCTFFlag(ctx, ch.ID, "task-1", "flag{test}", "worker")
	if err != nil {
		t.Fatalf("submit duplicate accepted: %v", err)
	}
	if dupAccepted.ID != accepted.ID || verdict != CTFSubmissionVerdictAccepted || !requiredReached || challengeSolved {
		t.Fatalf("duplicate accepted id=%d verdict=%s required=%v solved=%v", dupAccepted.ID, verdict, requiredReached, challengeSolved)
	}

	subs, err := d.ListCTFFlagSubmissions(ctx, ch.ID)
	if err != nil || len(subs) != 2 {
		t.Fatalf("submissions len=%d err=%v", len(subs), err)
	}
	solved := true
	list, total, err := d.ListCTFChallenges(ctx, CTFChallengeFilter{Query: title, Status: CTFStatusSolved, Solved: &solved})
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("solved filter total=%d len=%d err=%v", total, len(list), err)
	}
}

func TestCTFSubmitFlagCaseInsensitiveAndMultiFlag(t *testing.T) {
	ctx := context.Background()
	d := ctfTestDB(t)
	title := ctfTestTitle(t)
	ch, err := d.CreateCTFChallenge(ctx, CTFChallenge{
		Title: title, State: CTFChallengeStateReady, RequiredFlagCount: 2,
	})
	if err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	ctfCleanupChallenge(t, d, ch.ID)
	if _, err := d.AddCTFChallengeFlag(ctx, ch.ID, CTFChallengeFlagInput{ExpectedSHA256: HashCTFFlagValue("flag{A}", true)}); err != nil {
		t.Fatalf("add case-sensitive flag: %v", err)
	}
	insensitive := false
	if _, err := d.AddCTFChallengeFlag(ctx, ch.ID, CTFChallengeFlagInput{
		ExpectedSHA256: HashCTFFlagValue("flag{b}", false), CaseSensitive: &insensitive,
	}); err != nil {
		t.Fatalf("add case-insensitive flag: %v", err)
	}

	if _, verdict, _, _, err := d.SubmitCTFFlag(ctx, ch.ID, "task-1", "flag{a}", "worker"); err != nil || verdict != CTFSubmissionVerdictRejected {
		t.Fatalf("lowercase of case-sensitive flag verdict=%s err=%v", verdict, err)
	}
	acceptedB, verdict, requiredReached, challengeSolved, err := d.SubmitCTFFlag(ctx, ch.ID, "task-1", "FLAG{B}", "worker")
	if err != nil {
		t.Fatalf("submit case-insensitive: %v", err)
	}
	if verdict != CTFSubmissionVerdictAccepted || requiredReached || challengeSolved {
		t.Fatalf("flag B verdict=%s required=%v solved=%v", verdict, requiredReached, challengeSolved)
	}
	if acceptedB.Value != "FLAG{B}" || acceptedB.ValueSHA256 != HashCTFFlagValue("flag{b}", false) {
		t.Fatalf("case-insensitive accepted submission: %+v", acceptedB)
	}
	dupB, verdict, requiredReached, _, err := d.SubmitCTFFlag(ctx, ch.ID, "task-1", "flag{b}", "worker")
	if err != nil || dupB.ID != acceptedB.ID || verdict != CTFSubmissionVerdictAccepted || requiredReached {
		t.Fatalf("case-insensitive dedup: id=%d verdict=%s required=%v err=%v", dupB.ID, verdict, requiredReached, err)
	}
	acceptedA, verdict, requiredReached, challengeSolved, err := d.SubmitCTFFlag(ctx, ch.ID, "task-1", "flag{A}", "worker")
	if err != nil {
		t.Fatalf("submit flag A: %v", err)
	}
	if verdict != CTFSubmissionVerdictAccepted || !requiredReached || !challengeSolved {
		t.Fatalf("flag A verdict=%s required=%v solved=%v", verdict, requiredReached, challengeSolved)
	}
	if acceptedA.Value != "flag{A}" {
		t.Fatalf("flag A value: %+v", acceptedA)
	}
	dupAgain, verdict, requiredReached, challengeSolved, err := d.SubmitCTFFlag(ctx, ch.ID, "task-1", "flag{A}", "worker")
	if err != nil || dupAgain.ID != acceptedA.ID || verdict != CTFSubmissionVerdictAccepted || !requiredReached || challengeSolved {
		t.Fatalf("flag A dedup: id=%d verdict=%s required=%v solved=%v err=%v", dupAgain.ID, verdict, requiredReached, challengeSolved, err)
	}
	subs, err := d.ListCTFFlagSubmissions(ctx, ch.ID)
	if err != nil || len(subs) != 3 {
		t.Fatalf("submissions len=%d err=%v", len(subs), err)
	}
	got, err := d.GetCTFChallenge(ctx, ch.ID)
	if err != nil || got == nil || got.AcceptedFlagCount != 2 || got.SolvedAt == nil {
		t.Fatalf("multi-flag challenge state: %+v err=%v", got, err)
	}
}

func TestCTFUnverifiedAndVerify(t *testing.T) {
	ctx := context.Background()
	d := ctfTestDB(t)
	title := ctfTestTitle(t)
	ch, err := d.CreateCTFChallenge(ctx, CTFChallenge{Title: title, State: CTFChallengeStateReady})
	if err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	ctfCleanupChallenge(t, d, ch.ID)

	sub, verdict, requiredReached, challengeSolved, err := d.SubmitCTFFlag(ctx, ch.ID, "task-1", "flag{manual}", "worker")
	if err != nil {
		t.Fatalf("submit unverified: %v", err)
	}
	if verdict != CTFSubmissionVerdictUnverified || requiredReached || challengeSolved {
		t.Fatalf("unverified verdict=%s required=%v solved=%v", verdict, requiredReached, challengeSolved)
	}
	if sub.Value != "flag{manual}" {
		t.Fatalf("unverified must keep the value for operator confirmation: %+v", sub)
	}
	got, err := d.GetCTFChallenge(ctx, ch.ID)
	if err != nil || got == nil || got.SolvedAt != nil || got.Status != CTFStatusUnsolved {
		t.Fatalf("unverified must not solve challenge: %+v err=%v", got, err)
	}

	verified, requiredReached, challengeSolved, err := d.VerifyCTFSubmission(ctx, ch.ID, sub.ID, "manual")
	if err != nil {
		t.Fatalf("verify submission: %v", err)
	}
	if verified.Verdict != CTFSubmissionVerdictAccepted || !requiredReached || !challengeSolved {
		t.Fatalf("verified verdict=%s required=%v solved=%v", verified.Verdict, requiredReached, challengeSolved)
	}
	if verified.Value != "flag{manual}" {
		t.Fatalf("verified submission lost its value: %+v", verified)
	}
	again, requiredReached, challengeSolved, err := d.VerifyCTFSubmission(ctx, ch.ID, sub.ID, "manual")
	if err != nil || again.Verdict != CTFSubmissionVerdictAccepted || !requiredReached || challengeSolved {
		t.Fatalf("verify idempotency: verdict=%s required=%v solved=%v err=%v", again.Verdict, requiredReached, challengeSolved, err)
	}
	if _, _, _, err := d.VerifyCTFSubmission(ctx, ch.ID, 1<<62, "manual"); !errors.Is(err, ErrCTFFlagSubmissionNotFound) {
		t.Fatalf("verify missing submission err=%v", err)
	}

	// A rejected submission is not silently promotable.
	other, err := d.CreateCTFChallenge(ctx, CTFChallenge{Title: title + "-rejected", State: CTFChallengeStateReady})
	if err != nil {
		t.Fatalf("create other challenge: %v", err)
	}
	ctfCleanupChallenge(t, d, other.ID)
	if _, err := d.AddCTFChallengeFlag(ctx, other.ID, CTFChallengeFlagInput{ExpectedSHA256: HashCTFFlagValue("flag{right}", true)}); err != nil {
		t.Fatalf("add other flag: %v", err)
	}
	rejected, _, _, _, err := d.SubmitCTFFlag(ctx, other.ID, "task-2", "flag{wrong}", "worker")
	if err != nil || rejected.Verdict != CTFSubmissionVerdictRejected {
		t.Fatalf("submit rejected: verdict=%s err=%v", rejected.Verdict, err)
	}
	if _, _, _, err := d.VerifyCTFSubmission(ctx, other.ID, rejected.ID, "manual"); !errors.Is(err, ErrCTFFlagSubmissionNotVerifiable) {
		t.Fatalf("verify rejected err=%v", err)
	}
}

func TestCTFAttemptsAndTaskFields(t *testing.T) {
	ctx := context.Background()
	d := ctfTestDB(t)
	title := ctfTestTitle(t)
	ch, err := d.CreateCTFChallenge(ctx, CTFChallenge{Title: title, State: CTFChallengeStateReady})
	if err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	ctfCleanupChallenge(t, d, ch.ID)

	first, err := d.CreateTaskWithOptions("attempt 1 desc", "submit flag", TaskCreateOptions{
		Name: "attempt 1", ChallengeID: &ch.ID, AttemptNo: 1,
	})
	if err != nil {
		t.Fatalf("create attempt 1: %v", err)
	}
	if first.ChallengeID == nil || *first.ChallengeID != ch.ID || first.AttemptNo != 1 || first.TerminalReason != "" {
		t.Fatalf("attempt fields not persisted: %+v", first)
	}
	reloaded, err := d.GetTask(first.ID)
	if err != nil || reloaded == nil || reloaded.ChallengeID == nil || *reloaded.ChallengeID != ch.ID || reloaded.AttemptNo != 1 {
		t.Fatalf("get task challenge fields: %+v err=%v", reloaded, err)
	}

	active, err := d.ActiveCTFAttempt(ctx, ch.ID)
	if err != nil || active == nil || active.ID != first.ID {
		t.Fatalf("active attempt: %+v err=%v", active, err)
	}
	got, err := d.GetCTFChallenge(ctx, ch.ID)
	if err != nil || got == nil || got.Status != CTFStatusQueued || got.ActiveTaskID == nil || *got.ActiveTaskID != first.ID || got.AttemptsCount != 1 {
		t.Fatalf("challenge queued state: %+v err=%v", got, err)
	}
	if err := d.SetStatus(first.ID, "running"); err != nil {
		t.Fatalf("set running: %v", err)
	}
	if got, _ = d.GetCTFChallenge(ctx, ch.ID); got == nil || got.Status != CTFStatusRunning {
		t.Fatalf("challenge running state: %+v", got)
	}
	if err := d.SetPaused(first.ID, true); err != nil {
		t.Fatalf("set paused: %v", err)
	}
	if got, _ = d.GetCTFChallenge(ctx, ch.ID); got == nil || got.Status != CTFStatusPaused {
		t.Fatalf("challenge paused state: %+v", got)
	}
	if err := d.SetPaused(first.ID, false); err != nil {
		t.Fatalf("clear paused: %v", err)
	}
	if err := d.SetStatus(first.ID, "failed"); err != nil {
		t.Fatalf("set failed: %v", err)
	}
	if err := d.SetTerminalReason(first.ID, CTFTerminalReasonUserStop); err != nil {
		t.Fatalf("set terminal reason: %v", err)
	}
	reloaded, err = d.GetTask(first.ID)
	if err != nil || reloaded == nil || reloaded.TerminalReason != CTFTerminalReasonUserStop {
		t.Fatalf("terminal reason not persisted: %+v err=%v", reloaded, err)
	}
	if active, err = d.ActiveCTFAttempt(ctx, ch.ID); err != nil || active != nil {
		t.Fatalf("stopped attempt should not be active: %+v err=%v", active, err)
	}
	if got, _ = d.GetCTFChallenge(ctx, ch.ID); got == nil || got.Status != CTFStatusStopped || got.ActiveTaskID != nil {
		t.Fatalf("challenge stopped state: %+v", got)
	}
	if _, total, err := d.ListCTFChallenges(ctx, CTFChallengeFilter{Query: title, Status: CTFStatusStopped}); err != nil || total != 1 {
		t.Fatalf("stopped status filter total=%d err=%v", total, err)
	}

	second, err := d.CreateTaskWithOptions("attempt 2 desc", "submit flag", TaskCreateOptions{
		Name: "attempt 2", ChallengeID: &ch.ID, AttemptNo: 2,
	})
	if err != nil {
		t.Fatalf("create attempt 2: %v", err)
	}
	if err := d.SetStatus(second.ID, "running"); err != nil {
		t.Fatalf("set attempt 2 running: %v", err)
	}
	attempts, err := d.ListCTFAttempts(ctx, ch.ID)
	if err != nil || len(attempts) != 2 || attempts[0].ID != second.ID || attempts[0].AttemptNo != 2 || attempts[1].AttemptNo != 1 {
		t.Fatalf("list attempts: len=%d err=%v", len(attempts), err)
	}
	if got, _ = d.GetCTFChallenge(ctx, ch.ID); got == nil || got.AttemptsCount != 2 || got.Status != CTFStatusRunning || got.ActiveTaskID == nil || *got.ActiveTaskID != second.ID {
		t.Fatalf("challenge with two attempts: %+v", got)
	}

	plain, err := d.CreateTask("plain task", "goal", nil, 0, 0)
	if err != nil {
		t.Fatalf("create plain task: %v", err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(plain.ID) })
	if plain.ChallengeID != nil || plain.AttemptNo != 0 || plain.TerminalReason != "" {
		t.Fatalf("plain task should have zero CTF fields: %+v", plain)
	}
	if gotPlain, err := d.GetTask(plain.ID); err != nil || gotPlain == nil || gotPlain.ChallengeID != nil || gotPlain.AttemptNo != 0 {
		t.Fatalf("plain task scan with NULL challenge_id: %+v err=%v", gotPlain, err)
	}
	if active, err = d.ActiveCTFAttempt(ctx, plain.ID); err != nil || active != nil {
		t.Fatalf("plain task as challenge id should have no active attempt: %+v err=%v", active, err)
	}
}

func TestCTFOverviewAndMarkSolved(t *testing.T) {
	ctx := context.Background()
	d := ctfTestDB(t)
	before, err := d.CTFOverview(ctx)
	if err != nil {
		t.Fatalf("overview before: %v", err)
	}

	title := ctfTestTitle(t)
	solvedCh, err := d.CreateCTFChallenge(ctx, CTFChallenge{
		Title: title, State: CTFChallengeStateReady, Category: "crypto",
	})
	if err != nil {
		t.Fatalf("create solved challenge: %v", err)
	}
	ctfCleanupChallenge(t, d, solvedCh.ID)
	if _, err := d.AddCTFChallengeFlag(ctx, solvedCh.ID, CTFChallengeFlagInput{ExpectedSHA256: HashCTFFlagValue("flag{overview}", true)}); err != nil {
		t.Fatalf("add overview flag: %v", err)
	}
	if _, verdict, _, solved, err := d.SubmitCTFFlag(ctx, solvedCh.ID, "task-ov", "flag{overview}", "worker"); err != nil || verdict != CTFSubmissionVerdictAccepted || !solved {
		t.Fatalf("solve overview challenge: verdict=%s solved=%v err=%v", verdict, solved, err)
	}
	draftCh, err := d.CreateCTFChallenge(ctx, CTFChallenge{Title: title + "-draft", Category: "crypto"})
	if err != nil {
		t.Fatalf("create draft challenge: %v", err)
	}
	ctfCleanupChallenge(t, d, draftCh.ID)

	after, err := d.CTFOverview(ctx)
	if err != nil {
		t.Fatalf("overview after: %v", err)
	}
	if after.Total != before.Total+2 || after.Draft != before.Draft+1 || after.Ready != before.Ready+1 || after.Solved != before.Solved+1 {
		t.Fatalf("overview challenge deltas wrong: before=%+v after=%+v", before, after)
	}
	if after.Submissions != before.Submissions+1 || after.AcceptedSubmissions != before.AcceptedSubmissions+1 {
		t.Fatalf("overview submission deltas wrong: before=%+v after=%+v", before, after)
	}
	foundRecent := false
	for _, c := range after.RecentSolved {
		if c.ID == solvedCh.ID {
			foundRecent = true
			break
		}
	}
	if !foundRecent {
		t.Fatalf("solved challenge missing from recent_solved: %+v", after.RecentSolved)
	}
	categoryDelta := 0
	for _, stat := range after.Categories {
		if stat.Category == "crypto" {
			categoryDelta = stat.Total
		}
	}
	beforeCategory := 0
	for _, stat := range before.Categories {
		if stat.Category == "crypto" {
			beforeCategory = stat.Total
		}
	}
	if categoryDelta != beforeCategory+2 {
		t.Fatalf("crypto category delta=%d before=%d", categoryDelta, beforeCategory)
	}

	if solved, err := d.MarkCTFChallengeSolved(ctx, solvedCh.ID); err != nil || solved {
		t.Fatalf("mark already-solved should be false: solved=%v err=%v", solved, err)
	}
	if solved, err := d.MarkCTFChallengeSolved(ctx, draftCh.ID); err != nil || !solved {
		t.Fatalf("mark draft solved should be true: solved=%v err=%v", solved, err)
	}
	if solved, err := d.MarkCTFChallengeSolved(ctx, draftCh.ID); err != nil || solved {
		t.Fatalf("second mark should be false: solved=%v err=%v", solved, err)
	}
	if solved, err := d.MarkCTFChallengeSolved(ctx, 1<<62); !errors.Is(err, ErrCTFChallengeNotFound) || solved {
		t.Fatalf("mark missing err=%v solved=%v", err, solved)
	}
}

// TestCTFSubmitFlagConcurrentAccepted proves the row lock + transaction make
// only one concurrent accepted submission stamp solved_at.
func TestCTFSubmitFlagConcurrentAccepted(t *testing.T) {
	ctx := context.Background()
	d := ctfTestDB(t)
	title := ctfTestTitle(t)
	ch, err := d.CreateCTFChallenge(ctx, CTFChallenge{Title: title, State: CTFChallengeStateReady})
	if err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	ctfCleanupChallenge(t, d, ch.ID)
	values := []string{"flag{concurrent-1}", "flag{concurrent-2}"}
	for _, value := range values {
		if _, err := d.AddCTFChallengeFlag(ctx, ch.ID, CTFChallengeFlagInput{ExpectedSHA256: HashCTFFlagValue(value, true)}); err != nil {
			t.Fatalf("add flag %s: %v", value, err)
		}
	}

	type submitResult struct {
		solved   bool
		required bool
		err      error
	}
	results := make(chan submitResult, len(values))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, value := range values {
		value := value
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, verdict, required, solved, err := d.SubmitCTFFlag(ctx, ch.ID, "task-concurrent", value, "worker")
			if err == nil && verdict != CTFSubmissionVerdictAccepted {
				err = fmt.Errorf("verdict=%s", verdict)
			}
			results <- submitResult{solved: solved, required: required, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	solvedCount := 0
	for res := range results {
		if res.err != nil {
			t.Fatalf("concurrent submit: %v", res.err)
		}
		if !res.required {
			t.Fatalf("requiredReached should be true for accepted submissions")
		}
		if res.solved {
			solvedCount++
		}
	}
	if solvedCount != 1 {
		t.Fatalf("challengeSolved count = %d, want exactly 1", solvedCount)
	}
	got, err := d.GetCTFChallenge(ctx, ch.ID)
	if err != nil || got == nil || got.SolvedAt == nil || got.AcceptedFlagCount != 2 {
		t.Fatalf("challenge after concurrent submits: %+v err=%v", got, err)
	}
}

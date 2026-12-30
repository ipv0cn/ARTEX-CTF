package db

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// PatchFinding is all or nothing: an error in its last step must also undo the
// fields, the node mirror and the status side effects written before it.
func TestPatchFindingRollsBackEveryFieldOnError(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	ctx := context.Background()

	task, err := d.CreateTaskWithOptions("patch-finding", "test patch finding", TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	rec, err := d.Exploration(task.ExplorationID).RecordFinding(ctx, RecordFindingInput{
		TaskID: task.ID, ExplorationID: task.ExplorationID, Worker: "test",
		VulnClass: "sqli", Name: "original", Severity: "high", Summary: "summary",
	})
	if err != nil {
		t.Fatal(err)
	}
	fid := rec.FindingID
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM rsi_lessons WHERE id IN (SELECT lesson_id FROM rsi_lesson_evidence WHERE source_kind='finding' AND source_id=$1)`, fid)
		_, _ = d.DeleteFinding(fid)
	})

	type state struct {
		row, node string
	}
	read := func() (s state) {
		t.Helper()
		if err := d.QueryRow(`SELECT concat_ws('|', f.status, f.report_state, f.severity, f.name, f.vulnclass),
				n.payload::text
			FROM findings f JOIN exploration_nodes n ON n.id=f.node_id WHERE f.id=$1`, fid).Scan(&s.row, &s.node); err != nil {
			t.Fatal(err)
		}
		return s
	}
	str := func(s string) *string { return &s }
	patch := FindingPatch{
		Status: str(FindingConfirmed), ReportState: str(FindingReportSubmitted),
		Severity: str("low"), Name: str("renamed"), VulnClass: str("xss"),
	}

	before := read()
	injected := errors.New("injected lesson failure")
	prevHook := lessonSyncTxTestHook
	t.Cleanup(func() { lessonSyncTxTestHook = prevHook })
	lessonSyncTxTestHook = func(context.Context, *sql.Tx, int64) error { return injected }
	if _, _, err := d.PatchFinding(ctx, fid, patch); !errors.Is(err, injected) {
		t.Fatalf("PatchFinding: err=%v, want the injected error", err)
	}
	lessonSyncTxTestHook = prevHook
	if after := read(); after != before {
		t.Fatalf("failed patch left changes behind:\nbefore %+v\nafter  %+v", before, after)
	}

	from, found, err := d.PatchFinding(ctx, fid, patch)
	if err != nil || !found || from != FindingPending {
		t.Fatalf("PatchFinding = %q, %v, %v; want pending, true, nil", from, found, err)
	}
	after := read()
	if want := "confirmed|submitted|low|renamed|xss"; after.row != want {
		t.Errorf("finding row = %q, want %q", after.row, want)
	}
	var node sql.NullString
	if err := d.QueryRow(`SELECT concat_ws('|', n.payload->>'status', n.payload->>'report_state', n.payload->>'severity', n.payload->>'name', n.payload->>'vulnclass')
		FROM exploration_nodes n JOIN findings f ON f.node_id=n.id WHERE f.id=$1`, fid).Scan(&node); err != nil {
		t.Fatal(err)
	}
	if node.String != after.row {
		t.Errorf("node payload = %q, want the finding row %q", node.String, after.row)
	}

	// Sending the same report stage again repairs a node copy that is behind.
	if _, err := d.Exec(`UPDATE exploration_nodes SET payload=payload-'report_state' WHERE id=(SELECT node_id FROM findings WHERE id=$1)`, fid); err != nil {
		t.Fatal(err)
	}

	// A patch without a status does not wait for the evidence lock.
	err = d.WithEvidenceTx(ctx, func(*sql.Tx) error {
		short, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, _, err := d.PatchFinding(short, fid, FindingPatch{ReportState: patch.ReportState})
		return err
	})
	if err != nil {
		t.Errorf("patch while the evidence lock is held: %v", err)
	}
	if got := read(); got != after {
		t.Errorf("same report stage did not repair the node:\ngot  %+v\nwant %+v", got, after)
	}

	if _, found, err := d.PatchFinding(ctx, 999999999, patch); err != nil || found {
		t.Errorf("PatchFinding(unknown id): found=%v err=%v, want false, nil", found, err)
	}
}

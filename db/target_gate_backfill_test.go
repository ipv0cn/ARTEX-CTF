package db

import (
	"database/sql"
	"testing"
)

// TestTargetGateBackfillMigration0022 proves that migration 0022 backfills
// target_gate=true on existing active scoped tasks (legacy company scope,
// intercept rules, or task_scope) while leaving finished/unscoped tasks and
// explicitly opted-out tasks with target_gate=false.
func TestTargetGateBackfillMigration0022(t *testing.T) {
	t.Parallel()
	dsn := scratchDSN(t, "tg_backfill_0022")

	d, err := Open(dsn)
	if err != nil {
		t.Fatalf("initial Open: %v", err)
	}
	var coID int64
	if err := d.QueryRow(`INSERT INTO companies(name, nkey) VALUES ('Backfill Target Corp', 'backfill target corp') RETURNING id`).Scan(&coID); err != nil {
		t.Fatalf("insert company: %v", err)
	}

	// A legacy company-scoped task carries a task_scope(kind='company') row.
	newCompanyTask := func(name string, opts TaskCreateOptions) *Task {
		t.Helper()
		tk, err := d.CreateTaskWithOptions(name, "goal", opts)
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if _, err := d.Exec(`INSERT INTO task_scope(task_id, kind, company_id, source) VALUES ($1, 'company', $2, 'manual')`, tk.ID, coID); err != nil {
			t.Fatalf("insert %s company scope: %v", name, err)
		}
		return tk
	}

	off := false
	// 1) Active company-scoped task
	tCompany := newCompanyTask("active-company", TaskCreateOptions{})
	// 2) Active intercept-rule-scoped task
	tRule, err := d.CreateTaskWithOptions("active-rule", "goal", TaskCreateOptions{
		InterceptRules: []TaskInterceptRuleInput{{Kind: "exact_domain", Pattern: "target.example.com", Action: "allow", Enabled: true}},
	})
	if err != nil {
		t.Fatalf("create rule task: %v", err)
	}
	// 3) Active task_scope-scoped task
	tScope, err := d.CreateTaskWithOptions("active-task-scope", "goal", TaskCreateOptions{})
	if err != nil {
		t.Fatalf("create scope task: %v", err)
	}
	if _, err := d.Exec(`INSERT INTO task_scope(task_id, kind, domain, source) VALUES ($1, 'root_domain', 'scoped.example.com', 'manual')`, tScope.ID); err != nil {
		t.Fatalf("insert task_scope: %v", err)
	}
	// 4) Finished scoped task -> must stay false
	tDone := newCompanyTask("done-company", TaskCreateOptions{})
	// 5) Unscoped active task -> must stay false
	tUnscoped, err := d.CreateTaskWithOptions("active-unscoped", "goal", TaskCreateOptions{})
	if err != nil {
		t.Fatalf("create unscoped task: %v", err)
	}
	// 6) Explicitly opted-out active scoped task -> must stay false
	tOptOut := newCompanyTask("explicit-opt-out", TaskCreateOptions{TargetGate: &off})
	// 7) Active scoped task later explicitly turned off via UpdateTask -> must stay false
	tUpdatedOff := newCompanyTask("updated-opt-out", TaskCreateOptions{})
	if _, err := d.UpdateTask(tUpdatedOff.ID, TaskPatch{TargetGate: &off}); err != nil {
		t.Fatalf("UpdateTask opt-out: %v", err)
	}

	// Simulate legacy pre-0022 state for tasks 1..5 (target_gate=false, opt_out=false, done on #4).
	for _, id := range []int64{tCompany.ID, tRule.ID, tScope.ID, tDone.ID, tUnscoped.ID} {
		if _, err := d.Exec(`UPDATE tasks SET target_gate=FALSE, target_gate_opt_out=FALSE WHERE id=$1`, id); err != nil {
			t.Fatalf("reset legacy task %d: %v", id, err)
		}
	}
	if _, err := d.Exec(`UPDATE tasks SET status='done' WHERE id=$1`, tDone.ID); err != nil {
		t.Fatalf("mark done: %v", err)
	}
	// Remove migration 0022 marker so Open(dsn) re-runs 0022_target_gate_backfill.sql.
	if _, err := d.Exec(`DELETE FROM schema_migrations WHERE version >= 22`); err != nil {
		t.Fatalf("delete migration 22 marker: %v", err)
	}
	d.Close()

	// Re-open: migration 0022 executes.
	d2, err := Open(dsn)
	if err != nil {
		t.Fatalf("re-Open with migration 0022: %v", err)
	}
	defer d2.Close()

	check := func(name string, id int64, wantGate, wantOptOut bool) {
		t.Helper()
		var gate, optOut bool
		if err := d2.QueryRow(`SELECT target_gate, target_gate_opt_out FROM tasks WHERE id=$1`, id).Scan(&gate, &optOut); err != nil {
			if err == sql.ErrNoRows {
				t.Fatalf("%s: missing row", name)
			}
			t.Fatalf("%s: query: %v", name, err)
		}
		if gate != wantGate || optOut != wantOptOut {
			t.Errorf("%s (id=%d): got target_gate=%v opt_out=%v, want %v %v", name, id, gate, optOut, wantGate, wantOptOut)
		}
	}

	check("active-company", tCompany.ID, true, false)
	check("active-rule", tRule.ID, true, false)
	check("active-task-scope", tScope.ID, true, false)
	check("done-company", tDone.ID, false, false)
	check("active-unscoped", tUnscoped.ID, false, false)
	check("explicit-opt-out", tOptOut.ID, false, true)
	check("updated-opt-out", tUpdatedOff.ID, false, true)
}

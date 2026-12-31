package db

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// These helpers report a failed test cleanup instead of swallowing it: a silent
// failure leaves the test's rows behind for the next run on the same database.

// cleanupErr reports err from the cleanup step described by what.
func cleanupErr(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil {
		t.Errorf("cleanup %s: %v", what, err)
	}
}

// cleanupExec runs one cleanup statement. Matching no row is not an error.
func cleanupExec(t *testing.T, d *DB, query string, args ...any) {
	t.Helper()
	_, err := d.Exec(query, args...)
	cleanupErr(t, query, err)
}

// cleanupProfile deletes a profile through DeleteProfile. A profile the test
// already deleted is not an error.
func cleanupProfile(t *testing.T, d *DB, id int64) {
	t.Helper()
	if err := d.DeleteProfile(id); !errors.Is(err, ErrLLMProfileNotFound) {
		cleanupErr(t, fmt.Sprintf("profile %d", id), err)
	}
}

// legacyCompany inserts a company row for tests of the retained legacy
// company_id columns. Company management itself was retired.
func legacyCompany(t *testing.T, d *DB, name string) int64 {
	t.Helper()
	var id int64
	if err := d.QueryRow(`INSERT INTO companies(name, nkey) VALUES ($1, $1) RETURNING id`,
		fmt.Sprintf("%s %d", name, time.Now().UnixNano())).Scan(&id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM companies WHERE id=$1`, id) })
	return id
}

// addLegacyTaskCompanyScope records the pre-removal task_scope(kind='company')
// operator grant so tests of the retained lesson company scoping still see one.
func addLegacyTaskCompanyScope(t *testing.T, d *DB, taskID, companyID int64) {
	t.Helper()
	if _, err := d.Exec(`INSERT INTO task_scope(task_id, kind, company_id, source, approved_by_operator)
		VALUES ($1, 'company', $2, 'manual', true) ON CONFLICT DO NOTHING`, taskID, companyID); err != nil {
		t.Fatal(err)
	}
}

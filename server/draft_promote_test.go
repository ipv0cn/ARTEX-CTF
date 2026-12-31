package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func newStagedServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	return &Server{m: &Manager{dir: dir}}, dir
}

// A file attached in the new-task form is staged under drafts/<id>/uploads, and
// the description carries that absolute path. The worker only mounts its own
// task directory, so the file has to move into the run directory and the path
// has to be rewritten to one inside /workspace.
func TestPromoteStagedUploadsLeavesOrdinaryDescriptionsAlone(t *testing.T) {
	t.Parallel()
	s, dir := newStagedServer(t)
	description := "Scan https://target.lab.local/api and report the findings."
	out, err := s.promoteStagedUploads(9, description)
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	if out != description {
		t.Fatalf("description rewritten: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "tasks")); !os.IsNotExist(err) {
		t.Fatalf("a run directory was created for a description with no attachment")
	}
}

// A staged path whose file is gone, or that names a directory, keeps its original
// text and is reported: the task must still be created, but the operator has to
// know the attachment did not come along.
func TestPromoteStagedUploadsReportsWhatItCouldNotPromote(t *testing.T) {
	t.Parallel()
	s, dir := newStagedServer(t)
	missing := filepath.Join(dir, "drafts", "dr_x", "uploads", "gone.txt")
	if err := os.MkdirAll(filepath.Dir(missing), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := s.promoteStagedUploads(11, "see "+missing)
	if err == nil {
		t.Fatal("a missing attachment was reported as promoted")
	}
	if out != "see "+missing {
		t.Fatalf("a path that could not be promoted was rewritten: %s", out)
	}
}

// A symlink staged in the draft that points outside the workspace is not
// followed: the workspace root refuses it, the path stays as it was, and no copy
// of the outside file appears in the run directory.
func TestPromoteStagedUploadsRefusesASymlinkOutOfTheWorkspace(t *testing.T) {
	t.Parallel()
	s, dir := newStagedServer(t)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("not yours"), 0o600); err != nil {
		t.Fatal(err)
	}
	uploads := filepath.Join(dir, "drafts", "dr_sym", "uploads")
	if err := os.MkdirAll(uploads, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(uploads, "link.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	out, err := s.promoteStagedUploads(13, "see "+filepath.Join(uploads, "link.txt"))
	if err == nil {
		t.Fatal("a symlink out of the workspace was promoted")
	}
	if out != "see "+filepath.Join(uploads, "link.txt") {
		t.Fatalf("path rewritten despite the refusal: %s", out)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "tasks", "13", "main", "uploads", "link.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("the outside file was copied into the run directory")
	}
}

// The rewritten description has to reach the database: a later worker reads the
// task row, not the value this process happened to hold at creation time.
func TestPromoteStagedUploadsUsesTheHostPathWithoutSandbox(t *testing.T) {
	t.Parallel()
	s, dir := newStagedServer(t)
	staged := filepath.Join(dir, "drafts", "dr_loc", "uploads", "notes.txt")
	if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := s.promoteStagedUploads(14, "Read "+staged+".")
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	hostPath := filepath.Join(dir, "tasks", "14", "main", "uploads", "notes.txt")
	if !strings.Contains(out, hostPath) {
		t.Fatalf("rewritten path = %q, want the host path %q", out, hostPath)
	}
	if strings.Contains(out, "/workspace") {
		t.Fatalf("a container path was written for a run with no mount: %s", out)
	}
	if _, err := os.Stat(hostPath); err != nil {
		t.Fatalf("promoted file missing: %v", err)
	}
}

// Promotion runs inside creation, before the task is published to readers, so a
// request that can already reach the task never sees the staging path and never
// races the rewrite.
func TestCreateTaskHonorsContextWhileWaitingForTheCreationGate(t *testing.T) {
	t.Parallel()
	m := &Manager{}
	m.lockCreate()
	defer m.unlockCreate()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.createTaskWithContext(ctx, "waiting", "goal", db.TaskCreateOptions{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("create task: got %v, want context cancellation", err)
	}
}

// An uploaded basename cannot contain a slash, so a leftover reference stops at
// one: a description of repeated staging prefixes must not make every reference
// scan the rest of the text.
func TestPromoteStagedUploadsStopsALeftoverNameAtASlash(t *testing.T) {
	t.Parallel()
	s, dir := newStagedServer(t)
	staged := filepath.Join(dir, "drafts", "dr_ab12", "uploads")
	if err := os.MkdirAll(staged, 0o755); err != nil {
		t.Fatal(err)
	}
	// Built without filepath.Join, which would clean the ".." away.
	desc := strings.Repeat(staged+"/../../../tasks/1/main/pipe ", 8)
	_, err := s.promoteStagedUploads(7, desc)
	if err == nil {
		t.Fatal("a description full of staging prefixes promoted without a report")
	}
	if strings.Contains(err.Error(), "tasks/1/main") {
		t.Fatalf("a leftover name spanned slashes: %v", err)
	}
}

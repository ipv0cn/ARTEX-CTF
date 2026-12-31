package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

// sandboxRequired resets the process-wide egress state for one test.
func sandboxRequired(t *testing.T) {
	t.Helper()
	prev := agent.CurrentSandboxExecutor()
	agent.SetSandboxExecutor(nil)
	t.Cleanup(func() { agent.SetSandboxExecutor(prev) })
}

// canaryServer counts every request it receives. ip is the loopback address it
// listens on (127.0.0.1 or 127.0.0.2, both on lo).
func canaryServer(t *testing.T, ip string, h http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	hits := new(atomic.Int32)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if h != nil {
			h(w, r)
			return
		}
		_, _ = w.Write([]byte("CANARY_BODY"))
	}))
	ln, err := net.Listen("tcp", ip+":0")
	if err != nil {
		t.Fatalf("listen %s: %v", ip, err)
	}
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	return srv, hits
}

func openToolsPG(t *testing.T) *db.DB {
	t.Helper()
	dsn, _, err := db.DSN()
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	pg, err := db.Open(dsn)
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { pg.Close() })
	if err := pg.InitSecrets(t.TempDir()); err != nil {
		t.Fatalf("init secrets: %v", err)
	}
	return pg
}

func newTestTaskHandle(id, status string) *Task {
	t := &Task{ID: id}
	t.updateLifecycle(func(s *taskLifecycleState) {
		s.Status = status
	})
	return t
}

func setTestLocalExecution(t *testing.T) {
	t.Helper()
	prev := agent.CurrentSandboxExecutor()
	agent.SetSandboxExecutor(nil)
	t.Cleanup(func() { agent.SetSandboxExecutor(prev) })
}

func newArchiveSandboxFixture(t *testing.T) (*Server, *Task, int64, string) {
	t.Helper()
	skipWithoutDSN(t)
	t.Setenv("ARTEX_CONFIG", filepath.Join(t.TempDir(), "absent.json"))
	t.Setenv("ARTEX_JWT_KEY_DIR", t.TempDir())
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{ctx: ctx, m: m, engine: NewEngine(m)}
	task, err := m.CreateTask("sandbox archive", "preserve workspace", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := strconv.ParseInt(task.ID, 10, 64)
	t.Cleanup(func() {
		cancel()
		s.engine.StopTask(task.ID)
		_, _ = m.pg.Exec("DELETE FROM task_archives WHERE task_id=$1", id)
		_ = m.pg.DeleteTask(id)
	})
	if err := m.pg.SetPaused(id, true); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(m.dir, "tasks", task.ID, "i1", "result.txt")
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("archive fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	return s, task, id, file
}

func runHTTPSpec(t *testing.T, ctx context.Context, spec map[string]any) actool.Result {
	t.Helper()
	raw, _ := json.Marshal(spec)
	res, err := (&Server{}).runHTTPTool(ctx, "probe", raw, map[string]any{}, nil)
	if err != nil {
		t.Fatalf("runHTTPTool: %v", err)
	}
	return res
}

// Drop the in-memory handles so restore must reload the persisted task rows.
func reloadMemoryTasks(s *Server, tasks []*Task) {
	s.m.mu.Lock()
	for _, task := range tasks {
		delete(s.m.tasks, task.ID)
	}
	s.m.mu.Unlock()
	s.restoreTaskRuntimes()
}

// newSandboxPauseTestTask builds a manager, a server and a task for lifecycle
// tests. The task row lives in PostgreSQL (skipped when unavailable).
func newSandboxPauseTestTask(t *testing.T) (*Manager, *Server, *Task) {
	t.Helper()
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { m.Close() })
	task, err := m.CreateTask("pause regression", "test lifecycle only", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	tid := mustTaskID(t, task.ID)
	t.Cleanup(func() {
		// A failure test closes the manager connection. Cleanup uses its own handle.
		dsn, _, err := db.DSN()
		if err != nil {
			t.Error(err)
			return
		}
		pg, err := db.Open(dsn)
		if err != nil {
			t.Error(err)
			return
		}
		defer pg.Close()
		if err := pg.DeleteTask(tid); err != nil {
			t.Error(err)
		}
	})
	return m, newAdmissionTestServer(m, nil), task
}

package agent

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Autumn-27/norma/agentcore"
	actool "github.com/Autumn-27/norma/tool"
)

// Norma's background-task tools run commands in the panel process. A session
// without a shell tool must not gain one through them.
var backgroundTaskTools = []string{"Monitor", "TaskOutput", "TaskStop", "TaskList"}

// resetSessionTestState puts the process in the local execution path, with no
// tool augmentation or catalogue, for the duration of the test.
func resetSessionTestState(t *testing.T) {
	t.Helper()
	t.Setenv("AGENT_CORE_DISABLE_BACKGROUND_TASKS", "")
	oldEx, oldAug, oldRes := CurrentSandboxExecutor(), ToolAugment(), ToolResolve()
	t.Cleanup(func() {
		SetSandboxExecutor(oldEx)
		SetToolAugment(oldAug)
		SetToolResolve(oldRes)
	})
	SetSandboxExecutor(nil)
	SetToolAugment(nil)
	SetToolResolve(nil)
}

// offeredTools returns the tool names of the first model request, failing the
// test when the session never called the model.
func offeredTools(t *testing.T, p *captureToolNamesProvider) map[string]bool {
	t.Helper()
	p.mu.Lock()
	called := p.names != nil
	p.mu.Unlock()
	if !called {
		t.Fatal("the session never sent a model request")
	}
	return p.seen()
}

func assertNoBackgroundTaskTools(t *testing.T, p *captureToolNamesProvider) {
	t.Helper()
	got := offeredTools(t, p)
	for _, name := range backgroundTaskTools {
		if got[name] {
			t.Errorf("model was offered %s (offered: %v)", name, got)
		}
	}
}

// A session that has no Bash must still not gain a shell through Norma's
// background-task tools.
func TestSessionsWithoutBashOfferNoBackgroundTaskTools(t *testing.T) {
	resetSessionTestState(t)
	workDir := t.TempDir()

	t.Run("chat orchestration agent", func(t *testing.T) {
		// With finding-traffic binding on, the finding workflow keeps Auto's list
		// nil (with it off, it copies the list into a new empty slice), so this is
		// the setting under which a nil list reaches the session.
		oldBinding := FindingTrafficBindingEnabled()
		t.Cleanup(func() { SetFindingTrafficBindingEnabled(oldBinding) })
		SetFindingTrafficBindingEnabled(func() bool { return true })
		prov := &captureToolNamesProvider{}
		c := NewChatAgent(prov, "test-model", workDir, nil, 100000)
		if _, err := c.Chat(t.Context(), "auto", "conv-bgtools-auto-off", "hello", 1, 0, false, nil); err != nil {
			t.Fatal(err)
		}
		assertNoBackgroundTaskTools(t, prov)
		got := prov.seen()
		for _, name := range []string{"Bash", "Read", "Write", "Edit", "MultiEdit", "LS", "Glob", "Grep"} {
			if got[name] {
				t.Errorf("auto was offered Norma's default tool %s", name)
			}
		}
	})

	t.Run("main agent", func(t *testing.T) {
		d := testDB(t)
		t.Cleanup(func() { _ = d.Close() })
		expID, err := d.CreateExploration("bgtools main agent", "no background-task tools")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM explorations WHERE id=$1`, expID) })
		prov := &captureToolNamesProvider{}
		m := NewMainAgent(prov, "test-model", workDir, nil, 0, 1)
		if _, err := m.Chat(t.Context(), expID, 0, nil, d.Exploration(expID), "verify goal", "status?", nil, nil, nil, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		assertNoBackgroundTaskTools(t, prov)
	})
}

func TestHasShellTool(t *testing.T) {
	t.Parallel()
	if hasShellTool(nil) {
		t.Fatal("nil tool list reported a shell tool")
	}
	if hasShellTool([]actool.CoreTool{dummyTool("Read"), dummyTool("Grep")}) {
		t.Fatal("a session without a shell tool reported one")
	}
	if !hasShellTool([]actool.CoreTool{dummyTool("Read"), dummyTool("Bash")}) {
		t.Fatal("a session with Bash was not detected")
	}
	if !hasShellTool(append([]actool.CoreTool{dummyTool("Read")}, actool.ShellSessionTools()...)) {
		t.Fatal("a session with the interactive shell was not detected")
	}
}

// An agent whose interactive shell is on keeps the task manager its PTY
// sessions live on, even when Bash is not bound to it.
func TestInteractiveShellWithoutBashKeepsTaskManager(t *testing.T) {
	resetSessionTestState(t)
	prov := &captureToolNamesProvider{}
	s := newSession(agentcore.Options{Provider: prov, Tools: actool.ShellSessionTools(), NonStreaming: true, WorkingDir: t.TempDir()})
	defer s.Close()
	for _, err := range s.Prompt(t.Context(), "hello") {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := offeredTools(t, prov); !got["TaskList"] {
		t.Fatalf("a session with shell_open has no task manager (offered: %v)", got)
	}
}

// TestNoDirectNormaSessions keeps every session behind newSession: a direct
// agentcore.NewSession call would bring the background-task tools back. It covers
// the server and command packages too, and keeps agentcore.Run to the connection
// test, which sets the flag itself.
func TestNoDirectNormaSessions(t *testing.T) {
	t.Parallel()
	for _, root := range []string{".", "../server", "../cmd"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if filepath.Base(path) == "session.go" && filepath.Clean(filepath.Dir(path)) == "." {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text := string(src)
			if strings.Contains(text, "agentcore.NewSession(") {
				t.Errorf("%s calls agentcore.NewSession directly; use newSession", path)
			}
			if strings.Contains(text, "agentcore.Run(") && path != "provider.go" {
				t.Errorf("%s calls agentcore.Run directly; only the connection test may", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

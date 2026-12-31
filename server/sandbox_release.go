package server

import (
	"strings"
	"sync"

	"github.com/Autumn-27/artex/agent"
)

// isTaskChatBusy reports whether a main-agent chat turn for taskID is running.
func (s *Server) isTaskChatBusy(taskID string) bool {
	s.chatMu.Lock()
	busy := s.chatBusy[taskID]
	s.chatMu.Unlock()
	return busy
}

// clearPausedSandboxSeen keeps the legacy hook for callers that still notify
// task activity; the local execution path has no sandbox idle reaper.
func (s *Server) clearPausedSandboxSeen(string) {}

// checkSandboxCleanup has nothing to verify in the local execution path: there
// is no runner-owned worker or per-task network to remove.
func (s *Server) checkSandboxCleanup(string) error { return nil }

// releaseFinishedTask is the terminal hook. A task whose workers drained keeps its
// exec context, so its Python sessions are closed here.
func (s *Server) releaseFinishedTask(taskID string) {
	agent.ClosePyExecSessions(taskID)
	s.releaseFinishedTaskSandbox(taskID)
}

// releaseFinishedTaskSandbox is a no-op in the local execution path.
func (s *Server) releaseFinishedTaskSandbox(string) {}

// startStaleSandboxReap is a no-op in the local execution path.
func (s *Server) startStaleSandboxReap() {}

// lockTaskSandbox acquires the per-task lifecycle mutex shared with task
// resume/chat admission and engine activity admission. Keyed by task id in the
// Manager so DB-only tasks use the same lock as loaded tasks.
func (s *Server) lockTaskSandbox(taskID string) func() {
	if s == nil || s.m == nil {
		return func() {}
	}
	return s.m.lockTaskSandbox(taskID)
}

type taskSandboxLock struct {
	mu   sync.Mutex
	refs int
}

func (m *Manager) lockTaskSandbox(taskID string) func() {
	id := strings.TrimSpace(taskID)
	if m == nil || id == "" {
		return func() {}
	}
	m.sandboxLockMu.Lock()
	if m.sandboxLocks == nil {
		m.sandboxLocks = map[string]*taskSandboxLock{}
	}
	entry := m.sandboxLocks[id]
	if entry == nil {
		entry = &taskSandboxLock{}
		m.sandboxLocks[id] = entry
	}
	entry.refs++
	m.sandboxLockMu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		m.sandboxLockMu.Lock()
		entry.refs--
		if entry.refs == 0 && m.sandboxLocks[id] == entry {
			delete(m.sandboxLocks, id)
		}
		m.sandboxLockMu.Unlock()
	}
}

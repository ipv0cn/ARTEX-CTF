package server

import (
	"testing"

	"github.com/Autumn-27/artex/db"
)

// taskScopeFixture bundles a live Manager/Server/DB/AssetStore for tests that
// exercise operator task-level scope and egress behavior.
type taskScopeFixture struct {
	t  *testing.T
	m  *Manager
	s  *Server
	pg *db.DB
	as *db.AssetStore
}

func newTaskScopeFixture(t *testing.T) *taskScopeFixture {
	t.Helper()
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return &taskScopeFixture{t: t, m: m, s: &Server{m: m}, pg: m.pg, as: m.pg.Assets()}
}

func scopeHas(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

package server

import (
	"context"

	"github.com/Autumn-27/artex/db"
)

// retestSandboxContext prepares the context of a running retest. The local
// execution path gives a retest no separate worker sandbox, so the context is
// returned unchanged with a no-op cleanup.
func (s *Server) retestSandboxContext(ctx context.Context, r *db.FindingRetest) (context.Context, func(), error) {
	return ctx, func() {}, nil
}

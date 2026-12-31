package agent

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

// requireSandboxForTest resets the process-wide tool hooks for tests that
// exercise the panel-side target gate and egress policy directly.
func requireSandboxForTest(t *testing.T) {
	t.Helper()
	t.Setenv("AGENT_CORE_DISABLE_BACKGROUND_TASKS", "")
	oldAug, oldRes := ToolAugment(), ToolResolve()
	t.Cleanup(func() {
		SetToolAugment(oldAug)
		SetToolResolve(oldRes)
	})
	SetToolAugment(nil)
	SetToolResolve(nil)
}

// offlineResolver answers sandbox policy lookups from answers, without the
// network; any other name fails to resolve.
func offlineResolver(answers map[string]string) func(context.Context, string) ([]netip.Addr, error) {
	return func(_ context.Context, host string) ([]netip.Addr, error) {
		if ip, ok := answers[strings.ToLower(host)]; ok {
			return []netip.Addr{netip.MustParseAddr(ip)}, nil
		}
		return nil, fmt.Errorf("offline resolver: no answer for %q", host)
	}
}

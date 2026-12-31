package server

import (
	"testing"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/traffic"
)

// TestManagerSOCKS5OptInFlag covers the opt-in SOCKS5 CONNECT listener: the
// default is no listener, and ARTEX_SOCKS5_ADDR starts one.
//
// The former enforcement case seeded a global asset intercept rule; global
// rules were removed, and the unscoped SOCKS5 listener has no task context, so
// task-level block rules cannot reach it (target-gate enforcement for SOCKS5 is
// exercised with a task scope in the intercept package).
func TestManagerSOCKS5OptInFlag(t *testing.T) {
	// 1. Flag off (default): Manager starts NO SOCKS5 listener.
	t.Setenv(traffic.SOCKS5EnabledEnv, "")
	t.Setenv(traffic.SOCKS5AddrEnv, "")
	mOff, err := NewManager(t.TempDir(), "127.0.0.1:0")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = mOff.Close() })
	if mOff.traffic == nil {
		t.Fatal("expected HTTP recording proxy to start")
	}
	if got := mOff.traffic.SOCKS5Addr(); got != "" {
		t.Fatalf("SOCKS5Addr with flag off = %q, want empty", got)
	}

	// 2. Flag on (ARTEX_SOCKS5_ADDR=127.0.0.1:0): listener starts.
	t.Setenv(traffic.SOCKS5AddrEnv, "127.0.0.1:0")
	mOn, err := NewManager(t.TempDir(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mOn.Close() })
	if socksAddr := mOn.traffic.SOCKS5Addr(); socksAddr == "" {
		t.Fatal("expected SOCKS5 listener when ARTEX_SOCKS5_ADDR is set")
	}
}

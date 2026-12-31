package server

import (
	"context"
	"net/netip"
	"testing"

	pgdb "github.com/Autumn-27/artex/db"
)

// probeTestServer builds the minimal Server the pure and early-rejection paths
// of target_probe.go read: the task map and a non-nil (but never queried) DB
// pointer. No PostgreSQL or network connection is involved.
func probeTestServer(taskID string, gateOn bool) *Server {
	task := &Task{ID: taskID}
	task.targetGate.Store(gateOn)
	m := &Manager{
		pg:    &pgdb.DB{},
		tasks: map[string]*Task{taskID: task},
	}
	return &Server{m: m}
}

func TestTargetProbeRuleBlockedChecksURLHostAndPinnedIP(t *testing.T) {
	t.Parallel()
	rule := func(kind, pattern string, enabled bool) pgdb.AssetInterceptRule {
		return pgdb.AssetInterceptRule{Kind: kind, Pattern: pattern, Enabled: enabled}
	}
	cases := []struct {
		name       string
		rules      []pgdb.AssetInterceptRule
		host       string
		port       int
		pinnedHost string
		scheme     string
		want       bool
	}{
		{
			name:   "exact URL rule blocks the derived probe URL",
			rules:  []pgdb.AssetInterceptRule{rule("exact_url", "http://blocked.test:80/", true)},
			host:   "blocked.test",
			port:   80,
			scheme: "http",
			want:   true,
		},
		{
			name:   "host domain hits an exact domain rule",
			rules:  []pgdb.AssetInterceptRule{rule("exact_domain", "blocked.test", true)},
			host:   "BLOCKED.test.",
			port:   443,
			scheme: "https",
			want:   true,
		},
		{
			name:       "pinned IP hits an exact IP rule when the host is a domain",
			rules:      []pgdb.AssetInterceptRule{rule("exact_ip", "203.0.113.5", true)},
			host:       "rebind.test",
			port:       443,
			pinnedHost: "203.0.113.5",
			scheme:     "https",
			want:       true,
		},
		{
			name:       "pinned IP hits a CIDR rule",
			rules:      []pgdb.AssetInterceptRule{rule("cidr", "203.0.113.0/24", true)},
			host:       "rebind.test",
			port:       443,
			pinnedHost: "203.0.113.99",
			scheme:     "https",
			want:       true,
		},
		{
			name:       "a different pinned IP does not hit the IP rule",
			rules:      []pgdb.AssetInterceptRule{rule("exact_ip", "203.0.113.5", true)},
			host:       "rebind.test",
			port:       443,
			pinnedHost: "203.0.113.9",
			scheme:     "https",
			want:       false,
		},
		{
			name:   "host IP hits an exact IP rule",
			rules:  []pgdb.AssetInterceptRule{rule("exact_ip", "198.51.100.7", true)},
			host:   "198.51.100.7",
			port:   8080,
			scheme: "http",
			want:   true,
		},
		{
			name:   "unknown scheme checks both http and https URLs",
			rules:  []pgdb.AssetInterceptRule{rule("exact_url", "https://blocked.test:443/", true)},
			host:   "blocked.test",
			port:   443,
			scheme: "",
			want:   true,
		},
		{
			name:   "disabled rule never blocks",
			rules:  []pgdb.AssetInterceptRule{rule("exact_domain", "blocked.test", false)},
			host:   "blocked.test",
			port:   443,
			scheme: "https",
			want:   false,
		},
		{
			name:   "no rules never block",
			rules:  nil,
			host:   "blocked.test",
			port:   443,
			scheme: "https",
			want:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := probeTargetRuleBlocked(tc.rules, tc.host, tc.port, tc.pinnedHost, tc.scheme); got != tc.want {
				t.Fatalf("probeTargetRuleBlocked(%q, %d, pinned=%q, scheme=%q) = %v, want %v",
					tc.host, tc.port, tc.pinnedHost, tc.scheme, got, tc.want)
			}
		})
	}
}

func TestTargetProbeDialPinnedRejectsBadTargets(t *testing.T) {
	t.Parallel()
	s := probeTestServer("42", false)
	cases := []struct {
		name     string
		server   *Server
		taskID   string
		hostPort string
		scheme   string
	}{
		{name: "nil server", server: nil, taskID: "42", hostPort: "127.0.0.1:80", scheme: "http"},
		{name: "server without manager", server: &Server{}, taskID: "42", hostPort: "127.0.0.1:80", scheme: "http"},
		{name: "manager without database", server: &Server{m: &Manager{}}, taskID: "42", hostPort: "127.0.0.1:80", scheme: "http"},
		{name: "empty task id", server: s, taskID: "", hostPort: "127.0.0.1:80", scheme: "http"},
		{name: "non-numeric task id", server: s, taskID: "abc", hostPort: "127.0.0.1:80", scheme: "http"},
		{name: "unknown task", server: s, taskID: "999", hostPort: "127.0.0.1:80", scheme: "http"},
		{name: "missing port", server: s, taskID: "42", hostPort: "127.0.0.1", scheme: "http"},
		{name: "non-numeric port", server: s, taskID: "42", hostPort: "127.0.0.1:http", scheme: "http"},
		{name: "port zero", server: s, taskID: "42", hostPort: "127.0.0.1:0", scheme: "http"},
		{name: "port out of range", server: s, taskID: "42", hostPort: "127.0.0.1:70000", scheme: "http"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dial, scheme, ok := tc.server.targetProbeDialPinned(context.Background(), tc.taskID, tc.hostPort, tc.scheme)
			if ok || dial != nil || scheme != "" {
				t.Fatalf("targetProbeDialPinned(%q, %q) = dial=%v scheme=%q ok=%v, want nil \"\" false",
					tc.taskID, tc.hostPort, dial, scheme, ok)
			}
		})
	}
}

func TestTargetProbeGateRejectsInvalidTaskAndUnapprovedTarget(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gateOff := probeTestServer("42", false)
	gateOn := probeTestServer("42", true)

	if gateOff.probeTargetGateAllowedPinned(ctx, "42", "allowed.test", 443, "https", "", netip.Addr{}) != true {
		t.Fatal("gate disabled should allow the probe target")
	}
	// Gate on, no interceptor: fail closed instead of dialing.
	if gateOn.probeTargetGateAllowedPinned(ctx, "42", "allowed.test", 443, "https", "", netip.Addr{}) != false {
		t.Fatal("gate enabled without interceptor must reject the probe target")
	}
	if (&Server{}).probeTargetGateAllowed(ctx, "42", "allowed.test", 443, "https") != false {
		t.Fatal("server without manager must reject")
	}
	if (&Server{m: &Manager{}}).probeTargetGateAllowed(ctx, "42", "allowed.test", 443, "https") != false {
		t.Fatal("manager without database must reject")
	}
	for _, taskID := range []string{"", "0", "-1", "abc", "999"} {
		if gateOff.probeTargetGateAllowedPinned(ctx, taskID, "allowed.test", 443, "https", "", netip.Addr{}) {
			t.Fatalf("invalid or unknown task id %q must be rejected", taskID)
		}
	}
}

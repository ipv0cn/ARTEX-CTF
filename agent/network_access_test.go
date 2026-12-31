package agent

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/sandbox"
)

// In the local execution path there is no per-task egress proxy, so the
// network_access tool refuses a valid declaration without recording a request.
func TestNetworkAccessUnavailableInLocalMode(t *testing.T) {
	store := &networkScopeRecorder{}
	res, err := declareNetworkAccess(t.Context(), 7, store, []byte(`{"host":"example.invalid","reason":"operator task"}`))
	if err != nil || !res.IsError || !strings.Contains(res.Flatten(), "NETWORK_POLICY_UNAVAILABLE") {
		t.Fatalf("valid input: %v %s", err, res.Flatten())
	}
	if len(store.rows) != 0 {
		t.Fatal("local mode recorded an approval request")
	}
	for _, in := range []string{
		`{"host":"example.invalid","reason":""}`,
		`{"host":"https://example.invalid/a","reason":"task"}`,
		`{"host":"*.example.invalid","reason":"task"}`,
		`{"host":"198.51.100.0/24","reason":"task"}`,
		`{"host":"example.invalid","reason":"task"} {}`,
	} {
		res, _ := declareNetworkAccess(t.Context(), 7, store, []byte(in))
		if !res.IsError || !strings.Contains(res.Flatten(), "NETWORK_INVALID_INPUT") {
			t.Fatalf("%s: %s", in, res.Flatten())
		}
	}
}

func TestNetworkScopeRefreshRebuildsDomainPolicy(t *testing.T) {
	t.Parallel()
	domain := "old.example"
	ctx := WithSandboxRunInfo(t.Context(), SandboxRunInfo{TaskID: "7", ScopeDomains: []string{domain}, RefreshScope: func(context.Context) ([]string, []string, error) {
		return []string{domain}, nil, nil
	}})
	addresses := []netip.Addr{netip.MustParseAddr("2606:4700::1111"), netip.MustParseAddr("1.1.1.1")}
	ctx = sandbox.WithResolver(ctx, func(context.Context, string) ([]netip.Addr, error) { return addresses, nil })
	policy := SandboxEgressPolicy(ctx)
	for _, current := range []string{"old.example", "new.example"} {
		domain = current // Same-sized domain list must still invalidate the old cache.
		host := "sub." + current
		if ip, err := policy.ResolveAndCheck(ctx, host); err != nil || ip.String() != "1.1.1.1" {
			t.Fatalf("refreshed dual-stack scope: %v, %v", ip, err)
		}
		if err := policy.CheckURL(ctx, "https://"+host); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := policy.ResolveAndCheck(ctx, "sub.old.example"); err == nil {
		t.Fatal("dial retained revoked domain")
	}
	if err := policy.CheckURL(ctx, "https://sub.old.example"); err == nil {
		t.Fatal("URL retained revoked domain")
	}
	addresses = addresses[:1]
	if ip, err := policy.ResolveAndCheck(ctx, "new.example"); err != nil || ip != addresses[0] {
		t.Fatalf("refreshed IPv6-only scope: %v, %v", ip, err)
	}
	addresses = append(addresses, netip.MustParseAddr("169.254.169.254"))
	if err := policy.CheckURL(ctx, "https://new.example"); err == nil {
		t.Fatal("refreshed URL allowed a metadata DNS answer")
	}
}

// Upstream retests use ResolveScope; task contexts can carry both callbacks.
// Neither path may lose refreshes or fall back after a checked refresh fails.
func TestNetworkScopeRefreshKeepsUpstreamResolver(t *testing.T) {
	t.Parallel()
	for _, checked := range []bool{false, true} {
		t.Run(fmt.Sprint(checked), func(t *testing.T) {
			cidrs := []string{"198.51.100.7"}
			var readErr error
			info := SandboxRunInfo{TaskID: "7", ScopeCIDRs: []string{"198.51.100.8"}, ResolveScope: func() ([]string, []string) { return nil, cidrs }}
			if checked {
				info.RefreshScope = func(context.Context) ([]string, []string, error) { return nil, cidrs, readErr }
			}
			ctx := WithSandboxRunInfo(t.Context(), info)
			policy := SandboxEgressPolicy(ctx)
			for _, current := range []string{"198.51.100.7", "198.51.100.9"} {
				cidrs = []string{current}
				fresh, err := CurrentSandboxRunInfo(ctx)
				if err != nil || len(fresh.ScopeCIDRs) != 1 || fresh.ScopeCIDRs[0] != current {
					t.Fatalf("refresh: %+v %v", fresh, err)
				}
				if _, err := policy.ResolveAndCheck(ctx, current); err != nil {
					t.Fatal(err)
				}
				if _, err := policy.ResolveAndCheck(ctx, "198.51.100.8"); err == nil {
					t.Fatal("used stale scope")
				}
			}
			if checked {
				readErr = errors.New("store unavailable")
				if _, ok := ResolveSandboxRunInfo(ctx); ok {
					t.Fatal("legacy wrapper hid refresh failure")
				}
				if _, err := policy.ResolveAndCheck(ctx, cidrs[0]); err == nil {
					t.Fatal("fell back to unchecked resolver")
				}
			}
		})
	}
}

func TestNetworkScopeReloadForDNSAndHardDenies(t *testing.T) {
	t.Parallel()
	approved := []string{"old.example"}
	var refreshErr error
	ctx := WithSandboxRunInfo(t.Context(), SandboxRunInfo{TaskID: "7", ScopeDomains: approved, RefreshScope: func(context.Context) ([]string, []string, error) {
		return approved, []string{"198.51.100.0/24"}, refreshErr
	}})
	policy := SandboxEgressPolicy(ctx)
	if !policy.AllowsDomain("old.example") {
		t.Fatal("initial approval missing")
	}
	approved = []string{"new.example"}
	if policy.AllowsDomain("old.example") || !policy.AllowsDomain("new.example") {
		t.Fatal("DNS authorization retained stale scope")
	}
	policy.Never = []netip.Prefix{netip.MustParsePrefix("198.51.100.1/32")}
	resolved := 0
	policy.Resolver = func(context.Context, string) ([]netip.Addr, error) {
		resolved++
		return []netip.Addr{netip.MustParseAddr("198.51.100.1")}, nil
	}
	if _, err := policy.ResolveAndCheck(ctx, "new.example"); err == nil || resolved != 1 {
		t.Fatal("refresh dropped Resolver or Never")
	}
	refreshErr = errors.New("offline")
	if policy.AllowsDomain("new.example") {
		t.Fatal("failed refresh allowed DNS")
	}
}

// networkScopeRecorder records approval requests (none may be written in local
// mode).
type networkScopeRecorder struct {
	rows []db.TaskScope
}

func (s *networkScopeRecorder) AddAgentScope(id int64, kind, value, reason, source string) (db.TaskScope, error) {
	r := db.TaskScope{TaskID: id, Kind: kind, Domain: value, Reason: reason, Source: source}
	s.rows = append(s.rows, r)
	return r, nil
}

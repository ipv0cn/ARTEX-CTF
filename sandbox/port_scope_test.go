package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

func TestEgressPolicyPortScopeParsingAndValidation(t *testing.T) {
	t.Parallel()

	pol, err := NewEgressPolicy("t-parse",
		[]string{"example.com:8443", "*.sub.example.org:9443", "=api.example.com:8443", "anyport.example.net"},
		[]string{"10.0.0.2:19321", "10.0.0.2/32:19322", "10.0.0.0/24:8080", "[2001:db8::1]:8443", "[2001:db8::2]/128:8444", "[2001:db8:1::/48]:9000", "2001:db8:2::/48:9001", "198.51.100.0/24"},
		nil,
	)
	if err != nil {
		t.Fatalf("NewEgressPolicy valid port-scoped entries failed: %v", err)
	}
	// Port-restricted entries must NOT leak into the portless allowlists
	// (pol.Domains / pol.CIDRs carry only portless grants).
	if len(pol.Domains) != 1 || pol.Domains[0] != "anyport.example.net" {
		t.Fatalf("pol.Domains = %v, want [anyport.example.net]", pol.Domains)
	}
	if len(pol.CIDRs) != 1 || pol.CIDRs[0].String() != "198.51.100.0/24" {
		t.Fatalf("pol.CIDRs = %v, want [198.51.100.0/24]", pol.CIDRs)
	}

	// Invalid domain ports must fail closed.
	for _, badDom := range []string{
		"example.com:0",
		"example.com:65536",
		"example.com:-1",
		"example.com:abc",
		"example.com:",
		"example.com:80:443",
		"=api.example.com:0",
		"=api.example.com:65536",
		"=*.api.example.com:8443",
		":8443",
	} {
		if _, err := NewEgressPolicy("t-bad-dom", []string{badDom}, nil, nil); err == nil {
			t.Errorf("NewEgressPolicy accepted invalid domain %q, want error", badDom)
		}
	}

	// Invalid CIDR/IP ports must fail closed.
	for _, badCIDR := range []string{
		"10.0.0.2:0",
		"10.0.0.2:65536",
		"10.0.0.2:-1",
		"10.0.0.2:abc",
		"10.0.0.2:",
		"10.0.0.2/32:0",
		"10.0.0.2/32:65536",
		"10.0.0.0/24:abc",
		"[2001:db8::1]:0",
		"[2001:db8::1]:65536",
		"[2001:db8::1]/128:0",
		"[2001:db8::1]/128:abc",
		"[2001:db8::/32]:0",
		"2001:db8::/32:65536",
	} {
		if _, err := NewEgressPolicy("t-bad-cidr", nil, []string{badCIDR}, nil); err == nil {
			t.Errorf("NewEgressPolicy accepted invalid CIDR %q, want error", badCIDR)
		}
	}
}

func TestEgressPolicyPortEnforcementCheckAndPinned(t *testing.T) {
	t.Parallel()

	t.Run("ipv4 single host port restriction and union", func(t *testing.T) {
		pol, err := NewEgressPolicy("t-ip", nil, []string{"10.0.0.2/32:19321", "10.0.0.2/32:19322"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, port := range []int{19321, 19322} {
			if _, err := pol.Check(context.Background(), "10.0.0.2", port, "https-connect"); err != nil {
				t.Errorf("Check(10.0.0.2, %d) = %v, want allow", port, err)
			}
			if _, err := pol.CheckPinned(context.Background(), "10.0.0.2", port, netip.MustParseAddr("10.0.0.2"), "https-connect"); err != nil {
				t.Errorf("CheckPinned(10.0.0.2, %d) = %v, want allow", port, err)
			}
		}
		for _, deniedPort := range []int{18431, 80, 443, 22} {
			_, err := pol.Check(context.Background(), "10.0.0.2", deniedPort, "https-connect")
			if !errors.Is(err, ErrEgressDenied) {
				t.Fatalf("Check(10.0.0.2, %d) = %v, want ErrEgressDenied", deniedPort, err)
			}
			if got := EgressDenyDecision(err); got != EgressDecisionDenyPort {
				t.Errorf("Check(10.0.0.2, %d) decision = %q, want %q (err=%v)", deniedPort, got, EgressDecisionDenyPort, err)
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("%d", deniedPort)) {
				t.Errorf("error %q should mention denied port %d", err.Error(), deniedPort)
			}
			_, perr := pol.CheckPinned(context.Background(), "10.0.0.2", deniedPort, netip.MustParseAddr("10.0.0.2"), "https-connect")
			if !errors.Is(perr, ErrEgressDenied) || EgressDenyDecision(perr) != EgressDecisionDenyPort {
				t.Errorf("CheckPinned(10.0.0.2, %d) = %v (decision=%q), want deny_port", deniedPort, perr, EgressDenyDecision(perr))
			}
		}
		// Unrelated IP on allowed port is a regular scope deny, not deny_port.
		_, err = pol.Check(context.Background(), "10.0.0.3", 19321, "https-connect")
		if !errors.Is(err, ErrEgressDenied) || EgressDenyDecision(err) != "deny" {
			t.Errorf("Check(10.0.0.3, 19321) = %v (decision=%q), want deny", err, EgressDenyDecision(err))
		}
	})

	t.Run("ipv6 and cidr port restriction", func(t *testing.T) {
		pol, err := NewEgressPolicy("t-v6", nil, []string{"[2001:db8::1]/128:8443", "10.10.0.0/24:8080"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pol.Check(context.Background(), "2001:db8::1", 8443, "https-connect"); err != nil {
			t.Fatalf("Check([2001:db8::1], 8443) = %v, want allow", err)
		}
		if _, err := pol.Check(context.Background(), "2001:db8::1", 443, "https-connect"); !errors.Is(err, ErrEgressDenied) || EgressDenyDecision(err) != EgressDecisionDenyPort {
			t.Fatalf("Check([2001:db8::1], 443) = %v, want deny_port", err)
		}
		if _, err := pol.Check(context.Background(), "10.10.0.42", 8080, "https-connect"); err != nil {
			t.Fatalf("Check(10.10.0.42, 8080) = %v, want allow", err)
		}
		if _, err := pol.Check(context.Background(), "10.10.0.42", 80, "https-connect"); !errors.Is(err, ErrEgressDenied) || EgressDenyDecision(err) != EgressDecisionDenyPort {
			t.Fatalf("Check(10.10.0.42, 80) = %v, want deny_port", err)
		}
	})

	t.Run("exact_host and suffix domain port restriction", func(t *testing.T) {
		pol, err := NewEgressPolicy("t-dom", []string{"=api.example.com:8443", "example.org:9443"}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		pol.Resolver = func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		}

		// Exact host on 8443 allowed; 443/80 denied with deny_port; child subdomain denied.
		if _, err := pol.Check(context.Background(), "api.example.com", 8443, "https-connect"); err != nil {
			t.Fatalf("Check(api.example.com, 8443) = %v, want allow", err)
		}
		for _, badPort := range []int{443, 80} {
			if _, err := pol.Check(context.Background(), "api.example.com", badPort, "https-connect"); !errors.Is(err, ErrEgressDenied) || EgressDenyDecision(err) != EgressDecisionDenyPort {
				t.Errorf("Check(api.example.com, %d) = %v (decision=%q), want deny_port", badPort, err, EgressDenyDecision(err))
			}
		}
		if _, err := pol.Check(context.Background(), "sub.api.example.com", 8443, "https-connect"); !errors.Is(err, ErrEgressDenied) || EgressDenyDecision(err) != "deny" {
			t.Errorf("Check(sub.api.example.com, 8443) = %v, want deny", err)
		}

		// Suffix domain on 9443 allowed for apex and subdomain; 443 denied with deny_port.
		for _, host := range []string{"example.org", "a.b.example.org"} {
			if _, err := pol.Check(context.Background(), host, 9443, "https-connect"); err != nil {
				t.Errorf("Check(%s, 9443) = %v, want allow", host, err)
			}
			if _, err := pol.Check(context.Background(), host, 443, "https-connect"); !errors.Is(err, ErrEgressDenied) || EgressDenyDecision(err) != EgressDecisionDenyPort {
				t.Errorf("Check(%s, 443) = %v (decision=%q), want deny_port", host, err, EgressDenyDecision(err))
			}
		}

		// CheckURL enforces default scheme ports (80/443) vs explicit :port.
		if err := pol.CheckURL(context.Background(), "https://api.example.com:8443/v1"); err != nil {
			t.Errorf("CheckURL(https://api.example.com:8443/v1) = %v, want allow", err)
		}
		if err := pol.CheckURL(context.Background(), "https://api.example.com/v1"); !errors.Is(err, ErrEgressDenied) || EgressDenyDecision(err) != EgressDecisionDenyPort {
			t.Errorf("CheckURL(https://api.example.com/v1) = %v, want deny_port", err)
		}
		if err := pol.CheckURL(context.Background(), "http://example.org/v1"); !errors.Is(err, ErrEgressDenied) || EgressDenyDecision(err) != EgressDecisionDenyPort {
			t.Errorf("CheckURL(http://example.org/v1) = %v, want deny_port", err)
		}
	})

	t.Run("domain resolving to private IP enforces CIDR port restriction", func(t *testing.T) {
		// Domain allows all ports, but the resolved private IP is ONLY permitted on port 19321.
		pol, err := NewEgressPolicy("t-priv-dom", []string{"app.internal"}, []string{"10.0.0.2/32:19321"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		pol.Resolver = func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("10.0.0.2")}, nil
		}
		if _, err := pol.Check(context.Background(), "app.internal", 19321, "https-connect"); err != nil {
			t.Fatalf("Check(app.internal, 19321) = %v, want allow", err)
		}
		if _, err := pol.Check(context.Background(), "app.internal", 18431, "https-connect"); !errors.Is(err, ErrEgressDenied) || EgressDenyDecision(err) != EgressDecisionDenyPort {
			t.Fatalf("Check(app.internal, 18431) = %v (decision=%q), want deny_port", err, EgressDenyDecision(err))
		}
	})

	t.Run("portless union and deny rules override", func(t *testing.T) {
		pol, err := NewEgressPolicy("t-union", nil, []string{"10.0.0.2/32:19321", "10.0.0.0/24"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pol.Check(context.Background(), "10.0.0.2", 18431, "https-connect"); err != nil {
			t.Fatalf("portless covering CIDR should allow port 18431, got %v", err)
		}

		// Deny rule must still override port-specific allowlist.
		polDenied, err := NewEgressPolicy("t-deny",
			[]string{"=api.example.com:8443"},
			[]string{"10.0.0.2/32:19321"},
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := polDenied.SetDeny([]DenyRule{
			{Kind: "exact_ip", Pattern: "10.0.0.2"},
			{Kind: "exact_domain", Pattern: "api.example.com"},
		}); err != nil {
			t.Fatal(err)
		}
		polDenied.Resolver = func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		}
		if _, err := polDenied.Check(context.Background(), "10.0.0.2", 19321, "https-connect"); !errors.Is(err, ErrEgressDenied) {
			t.Fatalf("deny rule did not block 10.0.0.2:19321: %v", err)
		}
		if _, err := polDenied.Check(context.Background(), "api.example.com", 8443, "https-connect"); !errors.Is(err, ErrEgressDenied) {
			t.Fatalf("deny rule did not block api.example.com:8443: %v", err)
		}
	})
}

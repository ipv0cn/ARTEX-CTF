package sandbox

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

// These addresses are synthetic fixtures. No test dials a management network.
func TestManagementNetworksOverrideTaskScope(t *testing.T) {
	t.Setenv("ARTEX_LLM_PRIVATE_ENDPOINTS", "100.64.0.42:443")
	for _, cidrs := range [][]string{
		{"0.0.0.0/0", "::/0"},
		{"100.64.0.42/32", "fd7a:115c:a1e0::42/128"},
	} {
		p, err := NewEgressPolicy("management-test", []string{"allowed.example"}, cidrs, nil)
		if err != nil {
			t.Fatal(err)
		}
		var calls int
		p.Dialer = func(context.Context, string, string) (net.Conn, error) {
			calls++
			return nil, errors.New("unexpected fixture dial")
		}
		for _, host := range []string{"100.64.0.42", "fd7a:115c:a1e0::42", "::ffff:100.64.0.42", "64:ff9b::6440:2a", "2002:6440:2a::1"} {
			p.Resolver = tableResolver(map[string][]string{"device.allowed.example": {host}})
			for _, target := range []string{host, "device.allowed.example"} {
				if _, err := p.ResolveAndCheck(context.Background(), target); err == nil {
					t.Errorf("scope %v allowed %s", cidrs, target)
				}
				if err := p.CheckURL(context.Background(), "https://"+bracket(target)+"/"); err == nil {
					t.Errorf("scope %v allowed URL host %s", cidrs, target)
				}
				if _, _, err := p.DialPinned(context.Background(), target, 443, "test"); err == nil {
					t.Errorf("scope %v dialled %s", cidrs, target)
				}
			}
			if p.HostInScope(host) {
				t.Errorf("protected literal %s reported in scope", host)
			}
		}
		if calls != 0 {
			t.Fatalf("protected destinations reached dialer %d times", calls)
		}
	}
}

func TestManagementNetworkDNSAndScopeRefresh(t *testing.T) {
	p := dnsPolicy(t, []string{"0.0.0.0/0", "::/0"}, map[string][]string{
		"device.allowed.example": {"203.0.113.42"},
		"mixed.allowed.example":  {"100.64.0.42", "203.0.113.42"},
	})
	ctx := context.Background()
	if ip, err := p.ResolveAndCheck(ctx, "device.allowed.example"); err != nil || ip.String() != "203.0.113.42" {
		t.Fatalf("public answer = %v, %v", ip, err)
	}
	// The proxy can safely pin the public answer; URL validation cannot pin.
	if ip, err := p.ResolveAndCheck(ctx, "mixed.allowed.example"); err != nil || ip.String() != "203.0.113.42" {
		t.Fatalf("mixed answer = %v, %v", ip, err)
	}
	if err := p.CheckURL(ctx, "https://mixed.allowed.example/"); err == nil {
		t.Fatal("mixed answers accepted")
	}
	p.Resolver = tableResolver(map[string][]string{"device.allowed.example": {"fd7a:115c:a1e0::42"}})
	p.Reload = func(context.Context) (*EgressPolicy, error) {
		return NewEgressPolicy("management-test", []string{"allowed.example"}, []string{"0.0.0.0/0", "::/0"}, nil)
	}
	if _, err := p.ResolveAndCheck(ctx, "device.allowed.example"); err == nil {
		t.Fatal("changed DNS answer accepted after scope reload")
	}
	if err := p.CheckURL(ctx, "https://device.allowed.example/"); err == nil {
		t.Fatal("changed URL destination accepted")
	}
	for _, host := range []string{"10.1.2.3", "fd00:1::42", "100.63.255.255", "100.128.0.0", "203.0.113.42"} {
		if _, err := p.ResolveAndCheck(ctx, host); err != nil {
			t.Errorf("unrelated scoped address %s refused: %v", host, err)
		}
	}
}

// TestEgressPolicyWideScopeBlocksNeverAndLocalInterfaces verifies that even on
// panel-side EgressPolicies with an empty Never list, broad scopes such as
// 0.0.0.0/0 and ::/0 cannot open loopback, unspecified, link-local, metadata,
// or host local interface addresses, while still allowing public and non-never
// in-scope targets.
func TestEgressPolicyWideScopeBlocksNeverAndLocalInterfaces(t *testing.T) {
	hostAddrs(t, "203.0.113.7", "2001:4860::7")
	p, err := NewEgressPolicy("wide-scope", []string{"allowed.example"}, []string{"0.0.0.0/0", "::/0"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	blocked := []string{
		"127.0.0.1",
		"0.0.0.1",
		"169.254.0.1",
		"169.254.169.254",
		"168.63.129.16",
		"100.100.100.200",
		"::1",
		"::",
		"fe80::1",
		"203.0.113.7",
		"2001:4860::7",
	}
	for _, raw := range blocked {
		addr := netip.MustParseAddr(raw)
		if _, err := p.ResolveAndCheck(ctx, raw); err == nil {
			t.Errorf("wide scope ResolveAndCheck(%s) allowed, want denied", raw)
		}
		if err := p.CheckURL(ctx, "http://"+bracket(raw)+"/"); err == nil {
			t.Errorf("wide scope CheckURL(%s) allowed, want denied", raw)
		}
		if err := p.CheckURLPinned(ctx, "http://"+bracket(raw)+"/", addr); err == nil {
			t.Errorf("wide scope CheckURLPinned(%s) allowed, want denied", raw)
		}
		if p.HostInScope(raw) {
			t.Errorf("wide scope HostInScope(%s) = true, want false", raw)
		}
	}
	// Public non-local IPs remain allowed under 0.0.0.0/0.
	const pub = "93.184.216.34"
	if _, err := p.ResolveAndCheck(ctx, pub); err != nil {
		t.Errorf("wide scope ResolveAndCheck(%s) = %v, want allowed", pub, err)
	}
	if err := p.CheckURL(ctx, "https://"+pub+"/"); err != nil {
		t.Errorf("wide scope CheckURL(%s) = %v, want allowed", pub, err)
	}
	if err := p.CheckURLPinned(ctx, "https://"+pub+"/", netip.MustParseAddr(pub)); err != nil {
		t.Errorf("wide scope CheckURLPinned(%s) = %v, want allowed", pub, err)
	}

	// Internal RFC1918 scope with runner-supplied Never CIDRs blocks the
	// infrastructure subnet while admitting unrelated in-scope RFC1918 targets.
	rfc, err := NewEgressPolicy("rfc1918-scope", nil, []string{"172.16.0.0/12"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rfc.Never = append(CommonNeverPrefixes(), netip.MustParsePrefix("172.29.0.0/16"))
	if err := rfc.CheckURL(ctx, "http://172.29.0.10:8789/v1/health"); err == nil {
		t.Error("CheckURL allowed infrastructure subnet address in Never")
	}
	if err := rfc.CheckURL(ctx, "http://172.20.0.10/"); err != nil {
		t.Errorf("CheckURL refused non-never in-scope RFC1918 target: %v", err)
	}
}

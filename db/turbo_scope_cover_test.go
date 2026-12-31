package db

import "testing"

// grantsCoverScopePort holds Turbo to the operator's scope: a domain is
// covered by a granted domain or a parent of it, an address or range only when
// all of it sits inside one granted CIDR, and value scopes only by an exact
// match of the same kind. A company grant is no longer a scope kind.
func TestGrantsCoverScopePort(t *testing.T) {
	t.Parallel()
	grants := []ScopeEgress{
		{Kind: "domain", Value: "example.com"},
		{Kind: "domain", Value: "app.example.net"},
		{Kind: "cidr", Value: "203.0.113.0/24"},
		{Kind: "cidr", Value: "2001:db8::/32"},
		{Kind: "cidr", Value: "192.0.2.7"},
		{Kind: "keyword", Value: "acme"},
	}
	for _, tc := range []struct {
		kind   string
		domain string
		net    string
		want   bool
	}{
		{"root_domain", "example.com", "", true},
		{"subdomain", "API.Example.com.", "", true},
		{"subdomain", "deep.api.example.com", "", true},
		{"subdomain", "x.app.example.net", "", true},
		{"root_domain", "example.net", "", false},
		{"subdomain", "example.com.evil.example", "", false},
		{"subdomain", "notexample.com", "", false},
		{"subdomain", "", "", false},
		{"ip", "", "203.0.113.9/32", true},
		{"ip", "", "203.0.113.9", true},
		{"cidr", "", "203.0.113.128/25", true},
		{"cidr", "", "203.0.112.0/23", false},
		{"ip", "", "198.51.100.1/32", false},
		{"ip", "", "::ffff:203.0.113.5/128", true},
		{"ip", "", "2001:db8::1/128", true},
		{"ip", "", "192.0.2.7/32", true},
		{"ip", "", "192.0.2.8/32", false},
		{"company", "", "", false},
	} {
		if got := grantsCoverScopePort(grants, tc.kind, tc.domain, tc.net, "", 0); got != tc.want {
			t.Errorf("grantsCoverScopePort(%s, domain=%q, net=%q) = %v, want %v", tc.kind, tc.domain, tc.net, got, tc.want)
		}
	}
	if grantsCoverScopePort(nil, "subdomain", "example.com", "", "", 0) {
		t.Error("an empty grant set covered a domain")
	}
	for _, tc := range []struct {
		kind, value string
		want        bool
	}{{"keyword", "acme", true}, {"keyword", " ACME ", true}, {"keyword", "other", false}, {"app", "acme", false}, {"icp", "acme", false}} {
		if got := grantsCoverScopePort(grants, tc.kind, "", "", tc.value, 0); got != tc.want {
			t.Errorf("grantsCoverScopePort(%s, %q) = %v, want %v", tc.kind, tc.value, got, tc.want)
		}
	}
	if grantsCoverScopePort(nil, "keyword", "", "", "acme", 0) {
		t.Error("an empty grant set covered a keyword")
	}
}

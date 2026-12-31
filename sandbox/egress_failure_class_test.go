package sandbox

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

// The policy tells the caller why a connection did not happen: a refusal of the
// destination carries ErrEgressDenied; a failure to reach a decision does not.

func egressCheckError(pol *EgressPolicy, host string, port int) error {
	_, err := pol.Check(context.Background(), host, port, "https")
	return err
}

// TestEveryPolicyRefusalIsClassifiedAsADenial walks the refusal paths of the
// policy: each must carry ErrEgressDenied, so the client reads a denial and not
// a proxy failure.
func TestEveryPolicyRefusalIsClassifiedAsADenial(t *testing.T) {
	pol, err := NewEgressPolicy("task-class", []string{"in.example"}, []string{"203.0.113.0/24"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	pol.Resolver = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "private.in.example" {
			return []netip.Addr{netip.MustParseAddr("10.1.2.3")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("203.0.113.10")}, nil
	}
	cases := []struct {
		name string
		host string
		port int
	}{
		{"empty host", "", 443},
		{"invalid port", "in.example", 0},
		{"port out of range", "in.example", 70000},
		{"literal address out of scope", "198.51.100.7", 443},
		{"domain out of scope", "out.example", 443},
		{"in-scope name resolving only to a private address", "private.in.example", 443},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := egressCheckError(pol, tc.host, tc.port)
			if err == nil {
				t.Fatalf("Check(%q, %d) returned no error", tc.host, tc.port)
			}
			if !errors.Is(err, ErrEgressDenied) {
				t.Fatalf("error %q does not carry ErrEgressDenied", err)
			}
		})
	}
}

// TestEgressInternalFailureIsNotReportedAsADenial is the other half: a policy
// that could not be loaded, or a failure that is not a dial result, must not
// reach the client as a refusal of the target.
func TestEgressInternalFailureIsNotReportedAsADenial(t *testing.T) {
	pol := &EgressPolicy{Reload: func(context.Context) (*EgressPolicy, error) {
		return nil, errors.New("policy store unavailable")
	}}
	_, err := pol.Check(context.Background(), "example.test", 443, "https")
	if err == nil {
		t.Fatal("Check returned no error for a policy that could not be loaded")
	}
	if errors.Is(err, ErrEgressDenied) {
		t.Errorf("a policy that could not be loaded is reported as a refusal: %q", err)
	}

	// A refresh that answers with no policy at all is the same failure, and it
	// must not read as a refusal either.
	empty := &EgressPolicy{Reload: func(context.Context) (*EgressPolicy, error) { return nil, nil }}
	if _, err := empty.Check(context.Background(), "example.test", 443, "https"); err == nil {
		t.Fatal("Check accepted a refresh that returned no policy")
	} else if errors.Is(err, ErrEgressDenied) {
		t.Errorf("a refresh with no policy is reported as a refusal: %q", err)
	}
}

// TestDeniedfKeepsTheWrappedError pins that a refusal built around a wrapped
// error still renders that error and keeps it in the chain: fmt.Sprintf would
// print a %!w(...) diagnostic and drop the *url.Error behind it.
func TestDeniedfKeepsTheWrappedError(t *testing.T) {
	inner := &url.Error{Op: "parse", URL: "https://example.test/%zz", Err: errors.New("invalid URL escape")}
	err := deniedf("invalid URL %q: %w", "https://example.test/%zz", inner)
	if strings.Contains(err.Error(), "%!w") {
		t.Errorf("refusal message holds a formatting diagnostic: %q", err)
	}
	var parsed *url.Error
	if !errors.As(err, &parsed) {
		t.Errorf("the wrapped error is not in the chain: %q", err)
	}
	if !errors.Is(err, ErrEgressDenied) {
		t.Errorf("a refusal must carry ErrEgressDenied: %q", err)
	}
}

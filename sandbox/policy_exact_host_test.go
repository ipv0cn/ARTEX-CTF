package sandbox

import "testing"

// Approving a.example.test must not open a parent, a sibling, or a child.
// A suffix entry is still a suffix: operator scope does not become exact.
func TestApprovingExactHostDoesNotWidenEgress(t *testing.T) {
	p, err := NewEgressPolicy("task", []string{"=a.example.test"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.HostInScope("a.example.test") {
		t.Fatal("exact host denied")
	}
	for _, host := range []string{"b.example.test", "example.test", "www.a.example.test"} {
		if p.HostInScope(host) {
			t.Fatalf("approving a.example.test allowed %s", host)
		}
	}
	suffix, err := NewEgressPolicy("task", []string{"example.test"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !suffix.HostInScope("a.example.test") || !suffix.HostInScope("www.a.example.test") {
		t.Fatal("a suffix entry stopped allowing names under it")
	}
}

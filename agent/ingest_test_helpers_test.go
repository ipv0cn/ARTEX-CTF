package agent

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"

	"github.com/Autumn-27/artex/db"
)

func testJWT(alg, claims, signature string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"`+alg+`","typ":"JWT"}`)) + "." + enc([]byte(claims)) + "." + signature
}

// fakeSourceIngestBackend is the in-memory store used by ingest tests. The
// coverage frontier that ingest used to seed was removed; the frontier map is
// kept empty so assertions written against it stay meaningful (nothing is seeded).
type fakeFrontierKey struct {
	surface, vector, risk, actor string
}

type fakeSourceIngestBackend struct {
	mu           sync.Mutex
	inScopeHosts map[string]bool
	frontier     map[fakeFrontierKey]string
	facts        []*db.Node
	nextFactID   int64
}

func newFakeSourceIngestBackend(inScope ...string) *fakeSourceIngestBackend {
	hosts := map[string]bool{}
	for _, h := range inScope {
		hosts[strings.ToLower(strings.TrimSpace(h))] = true
	}
	return &fakeSourceIngestBackend{
		inScopeHosts: hosts,
		frontier:     map[fakeFrontierKey]string{},
		nextFactID:   1,
	}
}

func (f *fakeSourceIngestBackend) HostInDeclaredScope(_ int64, host string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inScopeHosts[strings.ToLower(strings.TrimSpace(host))], nil
}

func (f *fakeSourceIngestBackend) ListFactNodes() ([]*db.Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*db.Node, len(f.facts))
	copy(out, f.facts)
	return out, nil
}

func (f *fakeSourceIngestBackend) RecordFacts(facts []factItem) (int, int, []string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	written, existing := 0, 0
	for _, it := range facts {
		dup := false
		for _, n := range f.facts {
			var p struct {
				Summary string `json:"summary"`
				Detail  string `json:"detail"`
			}
			if json.Unmarshal(n.Payload, &p) == nil && p.Summary == it.Summary && p.Detail == it.Detail {
				dup = true
				break
			}
		}
		if dup {
			existing++
			continue
		}
		payload, _ := json.Marshal(map[string]any{
			"summary": it.Summary,
			"detail":  it.Detail,
			"source":  it.Source,
		})
		f.facts = append(f.facts, &db.Node{ID: f.nextFactID, Kind: db.KindFact, Payload: payload})
		f.nextFactID++
		written++
	}
	return written, existing, nil, nil
}

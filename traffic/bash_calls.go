package traffic

import (
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"strings"
	"sync"

	"github.com/Autumn-27/artex/egress"
	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

const bashCallOwnersKeep = 4096

func validBashCallToken(s string) bool {
	if len(s) < 16 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func newBashCallToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("traffic: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}

// BashLoopCall is the handle for one active Bash tool call tracked by BashLoopGuard.
type BashLoopCall struct {
	token    string
	guard    *BashLoopGuard
	taskID   string
	cancel   func()
	finished bool
	notes    []string            // told to the agent with the result of the call
	noted    map[string]struct{} // keys of these notes
	stopped  map[string]struct{} // hosts (egress.HostKey) a not-found storm closed to the call
	parallel bool                // runs code that sends requests in parallel (wire_hints.go)
	sent     map[uint64]int      // changing requests of such a call
}

// Token returns the per-call hex attribution token for this Bash call.
func (c *BashLoopCall) Token() string {
	if c == nil {
		return ""
	}
	return c.token
}

// BashLoopGuard tracks active Bash tool calls by their per-call attribution
// token. The recording proxy names the intent of a call and the recon and
// wire-hint observers add notes to the result of a call.
type BashLoopGuard struct {
	mu    sync.Mutex
	calls map[string]map[string]*BashLoopCall

	// owners says which intent started a call. It outlives the call: a command
	// left in the background still belongs to its intent.
	owners     map[string]int64 // task + "\x00" + token
	ownerOrder []string         // oldest first, at most bashCallOwnersKeep
}

// NewBashLoopGuard builds an empty guard.
func NewBashLoopGuard() *BashLoopGuard {
	return newBashLoopGuard()
}

func newBashLoopGuard() *BashLoopGuard {
	return &BashLoopGuard{calls: map[string]map[string]*BashLoopCall{}}
}

// BashLoopGuard returns this Traffic's guard, creating it on first use.
func (t *Traffic) BashLoopGuard() *BashLoopGuard {
	if t == nil {
		return nil
	}
	if g := t.bashLoop.Load(); g != nil {
		return g
	}
	t.bashLoopOnce.Do(func() {
		t.bashLoop.Store(NewBashLoopGuard())
	})
	return t.bashLoop.Load()
}

func (t *Traffic) bashLoopGuardIfSet() *BashLoopGuard {
	if t == nil {
		return nil
	}
	return t.bashLoop.Load()
}

// BeginBashCall registers an active Bash call for taskID and returns its
// handle with a cryptographically random callToken. cancel is called at most
// once when the call is stopped (not-found storm).
func (g *BashLoopGuard) BeginBashCall(taskID string, cancel func()) *BashLoopCall {
	if g == nil {
		return nil
	}
	taskID = strings.TrimSpace(taskID)
	g.mu.Lock()
	defer g.mu.Unlock()
	token := newBashCallToken()
	call := &BashLoopCall{
		token:  token,
		guard:  g,
		taskID: taskID,
		cancel: cancel,
	}
	if taskID != "" {
		if g.calls == nil {
			g.calls = map[string]map[string]*BashLoopCall{}
		}
		if g.calls[taskID] == nil {
			g.calls[taskID] = map[string]*BashLoopCall{}
		}
		g.calls[taskID][token] = call
	}
	return call
}

// BeginBashCallForIntent is BeginBashCall for a call that the intent intentID of
// the task makes, so that IntentOf can name it from the token.
func (g *BashLoopGuard) BeginBashCallForIntent(taskID string, intentID int64, cancel func()) *BashLoopCall {
	call := g.BeginBashCall(taskID, cancel)
	if call == nil || call.taskID == "" || intentID <= 0 {
		return call
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.owners == nil {
		g.owners = map[string]int64{}
	}
	if len(g.ownerOrder) >= bashCallOwnersKeep {
		delete(g.owners, g.ownerOrder[0])
		g.ownerOrder = g.ownerOrder[1:]
	}
	key := call.taskID + "\x00" + call.token
	g.owners[key] = intentID
	g.ownerOrder = append(g.ownerOrder, key)
	return call
}

// IntentOf returns the intent whose Bash call the token names, 0 when unknown.
func (g *BashLoopGuard) IntentOf(taskID, callToken string) int64 {
	if g == nil || taskID == "" || callToken == "" {
		return 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.owners[taskID+"\x00"+callToken]
}

// Finish unregisters the call and returns the notes the observers added to its
// result, or "" otherwise.
func (c *BashLoopCall) Finish() string {
	if c == nil || c.guard == nil {
		return ""
	}
	g := c.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if c.finished {
		return ""
	}
	c.finished = true
	if calls := g.calls[c.taskID]; calls != nil {
		delete(calls, c.token)
		if len(calls) == 0 {
			delete(g.calls, c.taskID)
		}
	}
	return strings.Join(c.notes, "\n")
}

// addNote adds text to the result of an active Bash call, once per key. It reports
// whether the call is still active.
func (g *BashLoopGuard) addNote(taskID, callToken, key, text string) bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	call := g.calls[taskID][callToken]
	if call != nil {
		call.note(key, text)
	}
	return call != nil
}

func (c *BashLoopCall) note(key, text string) {
	if _, ok := c.noted[key]; ok {
		return
	}
	if c.noted == nil {
		c.noted = map[string]struct{}{}
	}
	c.noted[key] = struct{}{}
	c.notes = append(c.notes, text)
}

// StopCall stops an active Bash call and adds the text to its result.
func (g *BashLoopGuard) StopCall(taskID, callToken, host, text string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	call := g.calls[taskID][callToken]
	if call == nil {
		g.mu.Unlock()
		return
	}
	call.note("stop "+host, text)
	if call.stopped == nil {
		call.stopped = map[string]struct{}{}
	}
	call.stopped[host] = struct{}{}
	cancel := call.cancel
	call.cancel = nil
	g.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// PreemptResponse returns the synthetic 429 for a request to a host a not-found
// storm stopped for the specific active Bash call (taskID, callToken), or nil.
func (g *BashLoopGuard) PreemptResponse(taskID, callToken, method string, u *url.URL) *mproxy.Response {
	if g == nil || u == nil {
		return nil
	}
	taskID = strings.TrimSpace(taskID)
	callToken = strings.TrimSpace(callToken)
	if taskID == "" || callToken == "" {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	call := g.calls[taskID][callToken]
	if call == nil || call.finished {
		return nil
	}
	if _, ok := call.stopped[egress.HostKey(u)]; ok {
		return proxyRefusal("[ARTEX-PROXY: command stopped, not-found storm]")
	}
	return nil
}

func boundedOneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) > max {
		return string(runes[:max])
	}
	return s
}

package agent

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Autumn-27/artex/traffic"
	actool "github.com/Autumn-27/norma/tool"
)

type fakeLocalBashCoreTool struct {
	actool.CoreTool
	callFn func(ctx context.Context, input json.RawMessage, tc *actool.ToolContext) (actool.Result, error)
}

func (f *fakeLocalBashCoreTool) Name() string { return "Bash" }
func (f *fakeLocalBashCoreTool) Call(ctx context.Context, input json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	return f.callFn(ctx, input, tc)
}

func TestLocalBashConcurrentCallsStayIsolatedAndPanicUnregisters(t *testing.T) {
	t.Setenv(traffic.BashPreemptRepeatEnv, "2")
	prev := CurrentSandboxExecutor()
	SetSandboxExecutor(nil)
	t.Cleanup(func() { SetSandboxExecutor(prev) })

	guard := traffic.NewBashLoopGuard()
	var mu sync.Mutex
	tokens := map[string]string{}
	started := make(chan string, 2)
	releaseA := make(chan struct{})

	tool := &sandboxBashTool{
		CoreTool: &fakeLocalBashCoreTool{
			callFn: func(ctx context.Context, input json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
				var in struct {
					Command string `json:"command"`
				}
				_ = json.Unmarshal(input, &in)
				if in.Command == "panic" {
					panic("boom inside bash")
				}
				var gotProxy string
				for _, kv := range tc.Env {
					if v, ok := strings.CutPrefix(kv, "HTTP_PROXY="); ok {
						gotProxy = v
					}
				}
				mu.Lock()
				tokens[in.Command] = gotProxy
				mu.Unlock()
				started <- in.Command
				if in.Command == "worker-a" {
					select {
					case <-releaseA:
						return actool.Text("worker A ok"), nil
					case <-ctx.Done():
						return actool.Text("worker A unexpectedly canceled"), nil
					}
				}
				<-ctx.Done()
				return actool.Text("worker B stopped"), nil
			},
		},
	}

	var muTok sync.Mutex
	activeTokens := []string{}
	ctx := WithRunInfo(context.Background(), RunInfo{TaskID: 55})
	ctx = WithBashLoopHooks(ctx, BashLoopHooks{
		Begin: func(taskID string, _ int64, cancel func()) BashLoopSession {
			call := guard.BeginBashCall(taskID, cancel)
			tok := call.Token()
			muTok.Lock()
			activeTokens = append(activeTokens, tok)
			muTok.Unlock()
			return BashLoopSession{
				CallToken: tok,
				ProxyURL: func(raw string) string {
					return raw + "?call=" + tok
				},
				Finish: call.Finish,
			}
		},
	})

	origEnv := []string{"HTTP_PROXY=http://127.0.0.1:8788", "HTTPS_PROXY=http://127.0.0.1:8788", "FOO=bar"}
	tc := &actool.ToolContext{WorkingDir: "/tmp", Env: origEnv}
	inA, _ := json.Marshal(map[string]any{"command": "worker-a"})
	inB, _ := json.Marshal(map[string]any{"command": "worker-b"})

	resACh := make(chan actool.Result, 1)
	resBCh := make(chan actool.Result, 1)
	go func() {
		res, _ := tool.Call(ctx, inA, tc)
		resACh <- res
	}()
	<-started
	go func() {
		res, _ := tool.Call(ctx, inB, tc)
		resBCh <- res
	}()
	<-started

	// Original tc.Env must not have been mutated.
	if origEnv[0] != "HTTP_PROXY=http://127.0.0.1:8788" {
		t.Fatalf("caller tc.Env was mutated: %v", origEnv)
	}
	mu.Lock()
	proxyA, proxyB := tokens["worker-a"], tokens["worker-b"]
	mu.Unlock()
	if proxyA == proxyB || !strings.Contains(proxyA, "?call=") || !strings.Contains(proxyB, "?call=") {
		t.Fatalf("per-call proxy URLs not isolated: A=%q B=%q", proxyA, proxyB)
	}

	// Preempt only worker B using its token.
	tokB := strings.SplitN(proxyB, "?call=", 2)[1]
	for i := 0; i < 2; i++ {
		guard.ObserveResponse(traffic.BashLoopSample{
			TaskID: "55", CallToken: tokB, ExchangeID: "b-" + string(rune('1'+i)), Method: "GET", Host: "target.test", Template: "/api/loop",
			Status: 200, ContentType: "application/json", Body: []byte(`{"ok":true}`), DurationMS: 10,
		})
	}
	select {
	case resB := <-resBCh:
		if !strings.Contains(resB.Flatten(), "ARTEX proxy loop preemption") {
			t.Fatalf("worker B missing preemption digest: %s", resB.Flatten())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker B did not return after preemption")
	}

	// Release worker A and verify it completed normally without preemption.
	close(releaseA)
	select {
	case resA := <-resACh:
		if strings.Contains(resA.Flatten(), "canceled") || strings.Contains(resA.Flatten(), "preemption") {
			t.Fatalf("worker A was affected by worker B preemption: %s", resA.Flatten())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker A did not finish")
	}

	// Panic inside callBash must still call Finish() via defer so call does not leak.
	var panicked bool
	inPanic, _ := json.Marshal(map[string]any{"command": "panic"})
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		_, _ = tool.Call(ctx, inPanic, tc)
	}()
	if !panicked {
		t.Fatal("expected panic to propagate")
	}
	muTok.Lock()
	panicTok := activeTokens[len(activeTokens)-1]
	muTok.Unlock()
	for i := 0; i < 3; i++ {
		guard.ObserveResponse(traffic.BashLoopSample{
			TaskID: "55", CallToken: panicTok, ExchangeID: "p-" + string(rune('1'+i)), Method: "GET", Host: "target.test", Template: "/api/loop",
			Status: 200, ContentType: "application/json", Body: []byte(`{"ok":true}`), DurationMS: 10,
		})
	}
	loopURL := &url.URL{Scheme: "http", Host: "target.test", Path: "/api/loop"}
	if resp := guard.PreemptResponse("55", panicTok, "GET", loopURL); resp != nil {
		t.Fatalf("panicked call leaked active registration: %+v", resp)
	}
}

// The text of the command reaches the proxy before the command runs, and what
// the proxy says is added to the result.
func TestBashToolShowsTheCommandToTheProxy(t *testing.T) {
	t.Parallel()
	var seen []string
	tool := &sandboxBashTool{CoreTool: &fakeLocalBashCoreTool{
		callFn: func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error) {
			seen = append(seen, "run")
			return actool.Text("output"), nil
		},
	}}
	ctx := WithBashLoopHooks(WithRunInfo(t.Context(), RunInfo{TaskID: 55, IntentID: 3}), BashLoopHooks{
		Begin: func(string, int64, func()) BashLoopSession {
			return BashLoopSession{Command: func(c string) { seen = append(seen, c) }, Finish: func() string { return "a hint" }}
		},
	})
	res, err := tool.Call(ctx, []byte(`{"command":"xargs -P 5"}`), &actool.ToolContext{})
	if err != nil || strings.Join(seen, "|") != "xargs -P 5|run" || !strings.Contains(res.Flatten(), "output") || !strings.Contains(res.Flatten(), "a hint") {
		t.Fatalf("%v %q %s", err, seen, res.Flatten())
	}
}

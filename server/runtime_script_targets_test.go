package server

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/artex/sandbox"
	actool "github.com/Autumn-27/norma/tool"
)

func TestRuntimeScriptTargetsThroughCustomHandlers(t *testing.T) {
	f := newTaskScopeFixture(t)

	task, err := f.m.CreateTask("script literals", "owned fixture", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	tid, _ := strconv.ParseInt(task.ID, 10, 64)
	t.Cleanup(func() { _ = f.pg.DeleteTask(tid) })
	gate := intercept.New(f.pg)
	scope := intercept.TargetScope{TaskID: task.ID, Enabled: func() bool { return true }, Interceptor: gate}
	info := agent.SandboxRunInfo{TaskID: task.ID, TaskDir: t.TempDir()}
	ctx := agent.WithSandboxRunInfo(intercept.WithTargetScope(t.Context(), scope), info)
	input := []byte(`{"command":"echo https://not-a-connection.invalid 198.51.100.1"}`)
	for _, key := range []string{"Bash"} {
		requests, res := gate.CheckTargets(ctx, scope, key, input)
		if len(requests) != 0 || res.Code != "" {
			t.Fatalf("%s: %+v %+v", key, requests, res)
		}
	}
	tc := &actool.ToolContext{WorkingDir: info.TaskDir}
	res, err := f.s.runCommandTool(ctx, "fixture_command", json.RawMessage(`{"command":"printf '%s' {args}"}`), map[string]any{"args": "https://not-a-connection.invalid"}, tc)
	if err != nil || res.IsError {
		t.Fatalf("command: %v %s", err, res.Flatten())
	}
	res, err = f.s.runScriptTool(ctx, "fixture_script", json.RawMessage(`{"code":"print('https://not-a-connection.invalid')"}`), nil, tc)
	if err != nil || res.IsError {
		t.Fatalf("script: %v %s", err, res.Flatten())
	}
	if _, err := f.as.CreateTaskInterceptRule(tid, "block", "exact_domain", "not-a-connection.invalid", "fixture", true); err != nil {
		t.Fatal(err)
	}
	res, err = f.s.runCommandTool(ctx, "fixture_command", json.RawMessage(`{"command":"printf '%s' {args}"}`), map[string]any{"args": "https://not-a-connection.invalid"}, tc)
	if err != nil || !res.IsError || !strings.Contains(res.Flatten(), intercept.TargetRuleBlocked) {
		t.Fatalf("block failed: %v %s", err, res.Flatten())
	}
}

func TestRuntimeScriptSkipStillRequiresApprovedProxyScope(t *testing.T) {
	f, ctx, scope := newRuntimeScriptFixture(t)
	tid, _ := strconv.ParseInt(scope.TaskID, 10, 64)
	if _, err := f.as.AddOperatorScope(tid, "ip", "198.51.100.7", "fixture approval"); err != nil {
		t.Fatal(err)
	}
	info, err := taskSandboxRunInfoChecked(f.pg, f.m.dir, scope.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := sandbox.NewEgressPolicy(scope.TaskID, info.ScopeDomains, info.ScopeCIDRs, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"198.51.100.7", "198.51.100.8"} {
		input, _ := json.Marshal(map[string]string{"command": "curl http://" + host})
		requests, res := scope.Interceptor.CheckTargets(ctx, scope, "Bash", input)
		if res.Code != "" || len(requests) != 0 {
			t.Fatalf("preflight: %+v %+v", requests, res)
		}
		_, err := policy.ResolveAndCheck(ctx, host)
		if (host == "198.51.100.7") != (err == nil) {
			t.Fatalf("scope check %s: %v", host, err)
		}
	}
}

func newRuntimeScriptFixture(t *testing.T) (*taskScopeFixture, context.Context, intercept.TargetScope) {
	t.Helper()
	f := newTaskScopeFixture(t)
	on := true
	task, err := f.pg.CreateTaskWithOptions("runtime target gates", "test", db.TaskCreateOptions{TargetGate: &on})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.pg.DeleteTask(task.ID) })
	gate := intercept.New(f.pg)
	scope := intercept.TargetScope{TaskID: strconv.FormatInt(task.ID, 10), Enabled: func() bool { return true }, Interceptor: gate}
	info, err := taskSandboxRunInfoChecked(f.pg, f.m.dir, scope.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	ctx := agent.WithSandboxRunInfo(intercept.WithTargetScope(t.Context(), scope), info)
	return f, ctx, scope
}

func TestRuntimeScriptAllowRuleStillRequiresPin(t *testing.T) {
	f, ctx, scope := newRuntimeScriptFixture(t)
	tid, _ := strconv.ParseInt(scope.TaskID, 10, 64)
	// Add it after context construction: policy must be read on each call.
	if _, err := f.as.CreateTaskInterceptRule(tid, "allow", "exact_ip", "198.51.100.7", "fixture", true); err != nil {
		t.Fatal(err)
	}
	info, err := taskSandboxRunInfoChecked(f.pg, f.m.dir, scope.TaskID)
	if err != nil || len(info.ScopeCIDRs) != 1 || info.ScopeCIDRs[0] != "198.51.100.7" {
		t.Fatalf("proxy allowlist: %+v, %v", info, err)
	}
	input := []byte(`{"command":"curl http://198.51.100.7/"}`)
	requests, result := scope.Interceptor.CheckTargets(ctx, scope, "Bash", input)
	if result.Code != "" || len(requests) != 1 || requests[0].Reason != "no_pin" {
		t.Fatalf("allow rule bypassed pin: %+v %+v", requests, result)
	}
	pending := scope.Interceptor.RequestTargets(ctx, scope, "Bash", input, requests, nil)
	if pending.Code != intercept.TargetApprovalPending || pending.PendingID == 0 {
		t.Fatalf("missing approval: %+v", pending)
	}
	detail, err := f.pg.GetInterceptDetail(pending.PendingID)
	if err != nil || detail == nil || detail.Audit == nil || len(detail.Audit.Targets) != 1 {
		t.Fatalf("missing audit row: %+v, %v", detail, err)
	}
	for _, kind := range []string{"command", "script"} {
		var res actool.Result
		if kind == "command" {
			res, err = f.s.runCommandTool(ctx, "fixture_command", json.RawMessage(`{"command":"curl http://198.51.100.7/"}`), nil, nil)
		} else {
			res, err = f.s.runScriptTool(ctx, "fixture_script", json.RawMessage(`{"code":"print('http://198.51.100.7/')"}`), nil, nil)
		}
		if err != nil || !res.IsError || !strings.Contains(res.Flatten(), intercept.TargetApprovalPending) {
			t.Fatalf("%s: %v %s", kind, err, res.Flatten())
		}
	}
}

func TestRuntimeScriptToolKindChangeKeepsHTTPGate(t *testing.T) {
	f, ctx, scope := newRuntimeScriptFixture(t)
	tool := &db.Tool{Key: "runtime_kind_change", Kind: "command", Enabled: true, Exec: json.RawMessage(`{"command":"echo {args}"}`)}
	if err := f.pg.CreateCustomTool(tool); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.pg.DeleteCustomTool(tool.Key) })
	// Construct the intent context while the catalog still says command.
	info, err := taskSandboxRunInfoChecked(f.pg, f.m.dir, scope.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	ctx = agent.WithSandboxRunInfo(ctx, info)
	tool.Kind, tool.Exec = "http", json.RawMessage(`{"url":"http://198.51.100.8/"}`)
	if err := f.pg.UpdateCustomTool(tool); err != nil {
		t.Fatal(err)
	}
	for _, call := range []struct{ name, input string }{
		{tool.Key, `{"url":"http://198.51.100.8/"}`},
		{"ExecuteExtraTool", `{"tool_name":"runtime_kind_change","params":{"url":"http://198.51.100.8/"}}`},
	} {
		requests, result := scope.Interceptor.CheckTargets(ctx, scope, call.name, []byte(call.input))
		if result.Code != "" || len(requests) != 1 || requests[0].Reason != "no_pin" {
			t.Fatalf("stale kind bypass: %+v %+v", requests, result)
		}
	}
	if result := intercept.GateRenderedURL(ctx, tool.Key, "http://198.51.100.8/"); result.Code != intercept.TargetApprovalPending {
		t.Fatalf("HTTP gate: %+v", result)
	}
}

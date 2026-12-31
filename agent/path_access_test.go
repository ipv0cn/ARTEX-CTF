package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/intercept"
)

func pathAccessContext(t *testing.T, reviewer func(context.Context, string, json.RawMessage) (intercept.Decision, bool)) context.Context {
	t.Helper()
	return WithSandboxRunInfo(t.Context(), SandboxRunInfo{
		TaskID:           "7",
		TaskDir:          "/app/data/tasks/7",
		ReviewPathAccess: reviewer,
	})
}

func runPathAccess(t *testing.T, ctx context.Context, body string) map[string]any {
	t.Helper()
	res, err := declarePathAccess(ctx, 7, nil, json.RawMessage(body))
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		return map[string]any{"error": res.Content[0].Text}
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &out); err != nil {
		t.Fatalf("result is not JSON: %v: %s", err, res.Content[0].Text)
	}
	return out
}

// The local execution path has no worker filesystem policy to grant into, so a
// valid request is refused without reaching the judge or persisting a row.
func TestPathAccessUnavailableInLocalMode(t *testing.T) {
	calls := 0
	ctx := pathAccessContext(t, func(context.Context, string, json.RawMessage) (intercept.Decision, bool) {
		calls++
		return intercept.Decision{Action: "allow", Message: "[model] allow"}, true
	})
	got := runPathAccess(t, ctx, `{"path":"/srv/data","access":"read","reason":"need the dataset"}`)
	errText, _ := got["error"].(string)
	if !strings.Contains(errText, "PATH_POLICY_UNAVAILABLE") {
		t.Fatalf("valid request = %v, want PATH_POLICY_UNAVAILABLE", got)
	}
	if calls != 0 {
		t.Fatalf("the judge was consulted in local mode (%d call(s))", calls)
	}
}

func TestPathAccessProtectedRootIsNotReviewed(t *testing.T) {
	calls := 0
	ctx := pathAccessContext(t, func(context.Context, string, json.RawMessage) (intercept.Decision, bool) {
		calls++
		return intercept.Decision{Action: "allow", Message: "[model] allow"}, true
	})
	got := runPathAccess(t, ctx, `{"path":"/data/panel","access":"read","reason":"x"}`)
	if got["status"] != "denied" {
		t.Fatalf("protected root = %v", got)
	}
	if calls != 0 {
		t.Fatalf("protected root reached review: calls=%d", calls)
	}
}

func TestPathAccessInvalidInputRejectedBeforePolicy(t *testing.T) {
	ctx := pathAccessContext(t, nil)
	for _, body := range []string{
		`{"path":"/srv/data","access":"execute","reason":"x"}`,
		`{"path":"/srv/data","access":"read","reason":""}`,
		`{"path":"/srv/data","access":"read","reason":"x","extra":1}`,
	} {
		got := runPathAccess(t, ctx, body)
		errText, _ := got["error"].(string)
		if !strings.Contains(errText, "PATH_INVALID_INPUT") {
			t.Fatalf("%s = %v, want PATH_INVALID_INPUT", body, got)
		}
	}
}

func TestPathAccessDescriptionListsTheAllowlist(t *testing.T) {
	t.Parallel()
	tool := (&ToolSet{}).pathAccess()
	desc := tool.Description()
	for _, want := range []string{"Landlock", "Already allowed", "/workspace", "/usr", "/tmp", "Interactive sessions never receive extra grants."} {
		if !strings.Contains(desc, want) {
			t.Errorf("tool description missing %q:\n%s", want, desc)
		}
	}
	b, _ := json.Marshal(tool.InputSchema())
	for _, want := range []string{`"path"`, `"access"`, `"read"`, `"write"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("schema missing %s: %s", want, b)
		}
	}
}

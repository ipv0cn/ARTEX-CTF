package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/hook"
	"github.com/Autumn-27/norma/llm"
)

func TestSandboxArgvBaseline(t *testing.T) {
	work := t.TempDir()
	chal := t.TempDir()
	argv, err := bwrapOptions{
		bwrapPath:    "bwrap",
		workDir:      work,
		challengeDir: chal,
		command:      "echo hi",
	}.argv()
	if err != nil {
		t.Fatalf("argv: %v", err)
	}
	if argv[0] != "bwrap" {
		t.Fatalf("argv[0] = %q, want bwrap", argv[0])
	}
	for _, want := range [][]string{
		{"--unshare-user-try"},
		{"--tmpfs", "/tmp"},
		{"--proc", "/proc"},
		{"--dev", "/dev"},
		{"--new-session"},
		{"--unshare-net"},
		{"--bind", work, work},
		{"--ro-bind", chal, chal},
		{"--chdir", work},
		{"--clearenv"},
		{"--setenv", "PATH", sandboxDefaultPATH},
		{"--", "/bin/bash", "-c", "echo hi"},
	} {
		if !containsSeq(argv, want...) {
			t.Errorf("argv missing %q; argv=%q", want, argv)
		}
	}
	for _, d := range sandboxSystemDirs {
		if _, err := os.Stat(d); err == nil {
			if !containsSeq(argv, "--ro-bind", d, d) {
				t.Errorf("argv missing system ro-bind %s; argv=%q", d, argv)
			}
		}
	}
}

func TestSandboxArgvNetworkToggle(t *testing.T) {
	work := t.TempDir()
	argv, err := bwrapOptions{
		bwrapPath:    "bwrap",
		workDir:      work,
		command:      "true",
		allowNetwork: true,
	}.argv()
	if err != nil {
		t.Fatalf("argv: %v", err)
	}
	if containsSeq(argv, "--unshare-net") {
		t.Errorf("--unshare-net present with allowNetwork=true: %q", argv)
	}
}

func TestSandboxArgvErrors(t *testing.T) {
	work := t.TempDir()
	base := func() bwrapOptions {
		return bwrapOptions{bwrapPath: "bwrap", workDir: work, command: "true"}
	}
	if _, err := (bwrapOptions{bwrapPath: "bwrap", workDir: "relative/dir", command: "true"}).argv(); err == nil {
		t.Error("relative workdir should fail")
	}
	if _, err := (bwrapOptions{bwrapPath: "bwrap", workDir: "", command: "true"}).argv(); err == nil {
		t.Error("empty workdir should fail")
	}
	if _, err := (bwrapOptions{bwrapPath: "bwrap", workDir: filepath.Join(work, "missing"), command: "true"}).argv(); err == nil {
		t.Error("missing workdir should fail")
	}
	o := base()
	o.challengeDir = filepath.Join(work, "no-such-challenge")
	if _, err := o.argv(); err == nil {
		t.Error("missing challenge dir should fail")
	}
	o = base()
	o.env = []string{"NO_EQUALS_SIGN"}
	if _, err := o.argv(); err == nil {
		t.Error("malformed env entry should fail")
	}
	o = base()
	o.bwrapPath = ""
	if _, err := o.argv(); !errors.Is(err, ErrBwrapUnavailable) {
		t.Errorf("empty bwrap path err = %v, want ErrBwrapUnavailable", err)
	}
}

func TestSandboxEnvWhitelist(t *testing.T) {
	work := t.TempDir()
	t.Setenv("SANDBOX_TEST_SECRET", "topsecret")
	t.Setenv("SANDBOX_TEST_ALLOW", "ok")
	t.Setenv("TERM", "xterm-256color-test")
	t.Setenv("LD_PRELOAD", "/tmp/evil.so")

	argv, err := bwrapOptions{
		bwrapPath:    "bwrap",
		workDir:      work,
		command:      "true",
		envWhitelist: []string{"SANDBOX_TEST_ALLOW", "LD_PRELOAD_NOT_SET"},
		env:          []string{"EXTRA=1", "PATH=/custom/bin"},
	}.argv()
	if err != nil {
		t.Fatalf("argv: %v", err)
	}
	env := envFromArgv(argv)
	if _, ok := env["SANDBOX_TEST_SECRET"]; ok {
		t.Error("non-whitelisted host secret leaked into sandbox env")
	}
	if _, ok := env["LD_PRELOAD"]; ok {
		t.Error("non-whitelisted LD_PRELOAD leaked into sandbox env")
	}
	if env["SANDBOX_TEST_ALLOW"] != "ok" {
		t.Errorf("whitelisted SANDBOX_TEST_ALLOW = %q, want ok", env["SANDBOX_TEST_ALLOW"])
	}
	if env["TERM"] != "xterm-256color-test" {
		t.Errorf("TERM = %q, want host value", env["TERM"])
	}
	if env["EXTRA"] != "1" {
		t.Errorf("EXTRA = %q, want 1", env["EXTRA"])
	}
	if env["PATH"] != "/custom/bin" {
		t.Errorf("PATH = %q, want explicit override /custom/bin", env["PATH"])
	}
	if env["HOME"] != work {
		t.Errorf("HOME = %q, want work dir", env["HOME"])
	}
	if env["TMPDIR"] != "/tmp" {
		t.Errorf("TMPDIR = %q, want /tmp", env["TMPDIR"])
	}
}

func TestSandboxCheckPath(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "attempt")
	chal := filepath.Join(root, "challenge")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{work, chal, outside, filepath.Join(work, "sub")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(work, "a.txt"), "a")
	writeFile(t, filepath.Join(chal, "q.txt"), "q")
	writeFile(t, filepath.Join(outside, "o.txt"), "o")
	if err := os.Symlink("/etc/passwd", filepath.Join(work, "leak")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "outlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(chal, filepath.Join(work, "challink")); err != nil {
		t.Fatal(err)
	}

	sb := NewSandbox(SandboxConfig{Enabled: true, WorkDir: work, ChallengeFilesDir: chal})
	cases := []struct {
		name  string
		path  string
		write bool
		ok    bool
	}{
		{"relative inside", "a.txt", false, true},
		{"relative write new", "sub/new.txt", true, true},
		{"absolute inside", filepath.Join(work, "sub", "x.txt"), true, true},
		{"challenge read", filepath.Join(chal, "q.txt"), false, true},
		{"challenge write existing", filepath.Join(chal, "q.txt"), true, false},
		{"challenge write new", filepath.Join(chal, "new.txt"), true, false},
		{"challenge read relative via ..", "../challenge/q.txt", false, true},
		{"absolute outside", "/etc/passwd", false, false},
		{"relative escape", "../outside/o.txt", false, false},
		{"symlink file escape read", "leak", false, false},
		{"symlink file escape write", "leak", true, false},
		{"symlink dir escape read", "outlink/o.txt", false, false},
		{"symlink dir escape write", "outlink/new.txt", true, false},
		{"symlink to challenge write", "challink/new.txt", true, false},
		{"symlink to challenge read", "challink/q.txt", false, true},
		{"empty path", "", false, false},
		{"dotdot normalized inside", "sub/../a.txt", true, true},
	}
	for _, tc := range cases {
		err := sb.CheckPath(tc.path, tc.write)
		if tc.ok && err != nil {
			t.Errorf("%s: CheckPath(%q, write=%v) = %v, want nil", tc.name, tc.path, tc.write, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("%s: CheckPath(%q, write=%v) = nil, want error", tc.name, tc.path, tc.write)
		}
	}
}

func TestSandboxValidate(t *testing.T) {
	fake := fakeBwrap(t)
	root := t.TempDir()
	work := filepath.Join(root, "attempt")
	chal := filepath.Join(root, "challenge")
	for _, d := range []string{work, chal} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	good := NewSandbox(SandboxConfig{Enabled: true, WorkDir: work, ChallengeFilesDir: chal, BwrapPath: fake})
	if err := good.Validate(); err != nil {
		t.Errorf("valid sandbox rejected: %v", err)
	}
	if err := NewSandbox(SandboxConfig{Enabled: true, WorkDir: "rel", BwrapPath: fake}).Validate(); err == nil {
		t.Error("relative workdir should not validate")
	}
	if err := NewSandbox(SandboxConfig{Enabled: true, WorkDir: work, ChallengeFilesDir: work, BwrapPath: fake}).Validate(); err == nil {
		t.Error("challenge dir == workdir should not validate")
	}
	if err := NewSandbox(SandboxConfig{Enabled: true, WorkDir: work, ChallengeFilesDir: root, BwrapPath: fake}).Validate(); err == nil {
		t.Error("challenge dir containing workdir should not validate")
	}
	missing := NewSandbox(SandboxConfig{Enabled: true, WorkDir: work, BwrapPath: filepath.Join(root, "no-bwrap")})
	if err := missing.Validate(); !errors.Is(err, ErrBwrapUnavailable) {
		t.Errorf("missing bwrap err = %v, want ErrBwrapUnavailable", err)
	}
	if err := NewSandbox(SandboxConfig{Enabled: false, WorkDir: work}).Validate(); err != nil {
		t.Errorf("inactive sandbox Validate should be nil, got %v", err)
	}
}

func TestSandboxHookFailClosed(t *testing.T) {
	work := t.TempDir()
	missing := filepath.Join(t.TempDir(), "no-such-bwrap")
	sb := NewSandbox(SandboxConfig{Enabled: true, WorkDir: work, BwrapPath: missing})

	blocked, msg, updated := hookResult(sb.preToolUse("Bash", []byte(`{"command":"echo hi","timeout_ms":1234}`)))
	if !blocked {
		t.Fatal("Bash should be blocked when bwrap is missing (fail closed)")
	}
	if updated != nil {
		t.Errorf("blocked call should not carry updated input: %s", updated)
	}
	if !strings.Contains(msg, "fail closed") || !strings.Contains(msg, "bwrap") {
		t.Errorf("block message = %q, want fail-closed bwrap explanation", msg)
	}

	blocked, msg, _ = hookResult(sb.preToolUse("shell_open", []byte(`{"command":"python3 -i"}`)))
	if !blocked || !strings.Contains(msg, "fail closed") {
		t.Errorf("shell_open should be blocked fail-closed; blocked=%v msg=%q", blocked, msg)
	}

	// File jail still applies even when bwrap is missing.
	blocked, _, _ = hookResult(sb.preToolUse("Read", []byte(`{"file_path":"/etc/passwd"}`)))
	if !blocked {
		t.Error("Read outside jail should be blocked")
	}
	blocked, _, _ = hookResult(sb.preToolUse("Read", []byte(`{"file_path":"a.txt"}`)))
	if blocked {
		t.Error("Read inside jail should not be blocked")
	}
}

func TestSandboxHookRewritePreservesFields(t *testing.T) {
	work := t.TempDir()
	fake := fakeBwrap(t)
	sb := NewSandbox(SandboxConfig{Enabled: true, WorkDir: work, BwrapPath: fake})

	in := `{"command":"echo hi","timeout_ms":1234,"run_in_background":true}`
	blocked, msg, updated := hookResult(sb.preToolUse("Bash", []byte(in)))
	if blocked {
		t.Fatalf("Bash unexpectedly blocked: %s", msg)
	}
	var got struct {
		Command         string `json:"command"`
		TimeoutMS       int    `json:"timeout_ms"`
		RunInBackground bool   `json:"run_in_background"`
	}
	if err := json.Unmarshal(updated, &got); err != nil {
		t.Fatalf("updated input invalid JSON: %v: %s", err, updated)
	}
	if got.TimeoutMS != 1234 || !got.RunInBackground {
		t.Errorf("non-command fields lost: %+v", got)
	}
	if !strings.Contains(got.Command, "--unshare-net") || !strings.Contains(got.Command, "-- /bin/bash -c 'echo hi'") {
		t.Errorf("rewritten command missing bwrap baseline: %s", got.Command)
	}
	if !strings.HasPrefix(got.Command, shellQuoteArg(fake)+" ") {
		t.Errorf("rewritten command should start with bwrap binary: %s", got.Command)
	}

	// shell_open uses the same command rewrite.
	blocked, msg, updated = hookResult(sb.preToolUse("shell_open", []byte(`{"command":"python3 -i","mode":"hands-free"}`)))
	if blocked {
		t.Fatalf("shell_open unexpectedly blocked: %s", msg)
	}
	if !strings.Contains(string(updated), "-- /bin/bash -c") {
		t.Errorf("shell_open command not wrapped: %s", updated)
	}

	// Empty command is left to the tool's own validation.
	blocked, _, updated = hookResult(sb.preToolUse("Bash", []byte(`{"command":"   "}`)))
	if blocked || updated != nil {
		t.Errorf("empty command should pass through unchanged; blocked=%v updated=%s", blocked, updated)
	}

	// Tools outside the sandbox surface pass through untouched.
	blocked, _, updated = hookResult(sb.preToolUse("WebFetch", []byte(`{"url":"http://example.com"}`)))
	if blocked || updated != nil {
		t.Errorf("WebFetch should pass through untouched; blocked=%v updated=%s", blocked, updated)
	}
}

func TestSandboxHookComposition(t *testing.T) {
	work := t.TempDir()
	fake := fakeBwrap(t)
	sb := NewSandbox(SandboxConfig{Enabled: true, WorkDir: work, BwrapPath: fake})
	orig := []byte(`{"command":"echo hi"}`)

	t.Run("base block wins", func(t *testing.T) {
		base := &fakeHookRunner{block: true}
		h := WithSandboxHook(base, sb)
		blocked, msg, _ := h.PreToolUse(context.Background(), "Bash", orig)
		if !blocked || msg != "base blocked" {
			t.Errorf("blocked=%v msg=%q, want base block", blocked, msg)
		}
		if string(base.seenInput) != string(orig) {
			t.Errorf("base saw %s, want original input", base.seenInput)
		}
	})

	t.Run("base updated input then sandbox wraps", func(t *testing.T) {
		base := &fakeHookRunner{update: []byte(`{"command":"echo base"}`)}
		h := WithSandboxHook(base, sb)
		blocked, msg, updated := h.PreToolUse(context.Background(), "Bash", orig)
		if blocked {
			t.Fatalf("unexpected block: %s", msg)
		}
		if string(base.seenInput) != string(orig) {
			t.Errorf("base saw %s, want original input", base.seenInput)
		}
		if !strings.Contains(string(updated), "echo base") || !strings.Contains(string(updated), "bwrap") {
			t.Errorf("sandbox did not wrap base-updated command: %s", updated)
		}
	})

	t.Run("post and stop delegate", func(t *testing.T) {
		base := &fakeHookRunner{}
		h := WithSandboxHook(base, sb)
		h.PostToolUse(context.Background(), "Bash", orig, []byte("ok"), false)
		if !base.postCalled {
			t.Error("PostToolUse not delegated")
		}
		prevent, _, _ := h.Stop(context.Background(), []llm.Message{})
		if prevent || !base.stopCalled {
			t.Errorf("Stop not delegated: prevent=%v called=%v", prevent, base.stopCalled)
		}
	})

	t.Run("inactive sandbox returns base", func(t *testing.T) {
		base := &fakeHookRunner{}
		var nilBase harness.HookRunner
		if got := WithSandboxHook(base, nil); got != base {
			t.Error("nil sandbox should return base unchanged")
		}
		inactive := NewSandbox(SandboxConfig{Enabled: false})
		if got := WithSandboxHook(base, inactive); got != base {
			t.Error("inactive sandbox should return base unchanged")
		}
		if got := WithSandboxHook(nilBase, nil); got != nil {
			t.Error("nil base + nil sandbox should stay nil")
		}
		wrapped := WithSandboxHook(nilBase, sb)
		if _, ok := wrapped.(*sandboxHookRunner); !ok {
			t.Errorf("active sandbox with nil base should wrap, got %T", wrapped)
		}
	})
}

func TestSandboxDisableSwitch(t *testing.T) {
	sb := NewSandbox(SandboxConfig{Enabled: true, WorkDir: t.TempDir()})
	if !sb.Active() {
		t.Fatal("sandbox should be active")
	}
	t.Setenv(SandboxDisableEnv, "1")
	if sb.Active() {
		t.Error("ARTEX_SANDBOX_DISABLE=1 should disable the sandbox")
	}
	t.Setenv(SandboxDisableEnv, "")
	disabled := NewSandbox(SandboxConfig{Enabled: true, Disabled: true, WorkDir: t.TempDir()})
	if disabled.Active() {
		t.Error("Config.Disabled should disable the sandbox")
	}
	off := NewSandbox(SandboxConfig{Enabled: false, WorkDir: t.TempDir()})
	if off.Active() {
		t.Error("Enabled=false should be inactive")
	}
}

func TestResolveSandboxFor(t *testing.T) {
	if got := resolveSandboxFor(nil, 1, "/tmp"); got != nil {
		t.Errorf("nil resolver = %v, want nil", got)
	}
	disabled := NewSandbox(SandboxConfig{Enabled: false})
	if got := resolveSandboxFor(func(int64) *Sandbox { return disabled }, 1, "/tmp"); got != nil {
		t.Errorf("disabled resolver = %v, want nil", got)
	}
	fallback := t.TempDir()
	active := NewSandbox(SandboxConfig{Enabled: true})
	got := resolveSandboxFor(func(id int64) *Sandbox {
		if id != 42 {
			t.Errorf("resolver got task %d, want 42", id)
		}
		return active
	}, 42, fallback)
	if got == nil || got.WorkDir() != fallback {
		t.Errorf("fallback workdir not filled: %v", got)
	}
	configured := t.TempDir()
	activeCfg := NewSandbox(SandboxConfig{Enabled: true, WorkDir: configured})
	got = resolveSandboxFor(func(int64) *Sandbox { return activeCfg }, 1, fallback)
	if got == nil || got.WorkDir() != configured {
		t.Errorf("configured workdir should win: %v", got)
	}
}

func TestBwrapIsolation(t *testing.T) {
	if err := BwrapAvailable(""); err != nil {
		t.Skipf("bwrap 不可用，跳过隔离测试: %v", err)
	}
	root := t.TempDir()
	work := filepath.Join(root, "attempt")
	chal := filepath.Join(root, "challenge")
	for _, d := range []string{work, chal} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(work, "seed.txt"), "seed")
	writeFile(t, filepath.Join(chal, "loot.txt"), "flag{readonly}")
	t.Setenv("HOST_SECRET_TEST", "leakme")

	sb := NewSandbox(SandboxConfig{
		Enabled:           true,
		WorkDir:           work,
		ChallengeFilesDir: chal,
		Env:               []string{"CUSTOM=inside"},
	})
	if err := sb.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	inner := strings.Join([]string{
		"pwd",
		"cat seed.txt",
		"echo writable > created.txt && cat created.txt",
		"cat " + shellQuoteArg(filepath.Join(chal, "loot.txt")),
		"echo nope > " + shellQuoteArg(filepath.Join(chal, "loot.txt")) + " 2>&1 || echo CHAL_RO_OK",
		"ls /home 2>&1 || echo NO_HOME",
		"echo SECRET=${HOST_SECRET_TEST:-unset}",
		"echo CUSTOM=$CUSTOM",
		"test -e /proc/self && echo PROC_OK",
		"ip link 2>/dev/null | grep -q ': eth' && echo NET_UP || echo NET_DOWN",
	}, "\n")
	wrapped, err := sb.WrapCommand(inner)
	if err != nil {
		t.Fatalf("WrapCommand: %v", err)
	}
	out := runBash(t, wrapped)
	for _, want := range []string{
		work,
		"seed",
		"writable",
		"flag{readonly}",
		"CHAL_RO_OK",
		"NO_HOME",
		"SECRET=unset",
		"CUSTOM=inside",
		"PROC_OK",
		"NET_DOWN",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("sandbox output missing %q\n--- output ---\n%s", want, out)
		}
	}
	if b, err := os.ReadFile(filepath.Join(work, "created.txt")); err != nil || strings.TrimSpace(string(b)) != "writable" {
		t.Errorf("expected writable work dir file, got %q err=%v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(chal, "loot.txt")); err != nil || strings.TrimSpace(string(b)) != "flag{readonly}" {
		t.Errorf("challenge file changed: %q err=%v", b, err)
	}
}

func TestWrapBashArgvPackage(t *testing.T) {
	if err := BwrapAvailable(""); err != nil {
		t.Skipf("bwrap 不可用: %v", err)
	}
	work := t.TempDir()
	argv, err := WrapBashArgv(work, "echo ok", false)
	if err != nil {
		t.Fatalf("WrapBashArgv: %v", err)
	}
	if !containsSeq(argv, "--unshare-net") || !containsSeq(argv, "--", "/bin/bash", "-c", "echo ok") {
		t.Errorf("unexpected argv: %q", argv)
	}
	if _, err := WrapBashArgv("relative", "true", false); err == nil {
		t.Error("relative workdir should fail")
	}
}

// --- helpers ---

type fakeHookRunner struct {
	block      bool
	update     []byte
	seenInput  []byte
	postCalled bool
	stopCalled bool
}

func (f *fakeHookRunner) PreToolUse(_ context.Context, _ string, input []byte) (bool, string, []byte) {
	f.seenInput = append([]byte(nil), input...)
	if f.block {
		return true, "base blocked", nil
	}
	if len(f.update) > 0 {
		return false, "", f.update
	}
	return false, "", nil
}

func (f *fakeHookRunner) PostToolUse(context.Context, string, []byte, []byte, bool) {
	f.postCalled = true
}

func (f *fakeHookRunner) Stop(context.Context, []llm.Message) (bool, []string, string) {
	f.stopCalled = true
	return false, nil, ""
}

func hookResult(r hook.Result) (bool, string, []byte) {
	if r.Decision == "block" {
		return true, r.Message, nil
	}
	return false, r.Message, r.UpdatedInput
}

func fakeBwrap(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "bwrap")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runBash(t *testing.T, command string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "bash", "-c", command).CombinedOutput()
	if err != nil {
		t.Fatalf("bash failed: %v\n%s", err, out)
	}
	return string(out)
}

func containsSeq(argv []string, want ...string) bool {
	if len(want) == 0 {
		return true
	}
	for i := 0; i+len(want) <= len(argv); i++ {
		match := true
		for j := range want {
			if argv[i+j] != want[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func envFromArgv(argv []string) map[string]string {
	out := map[string]string{}
	for i := 0; i+2 < len(argv); i++ {
		if argv[i] == "--setenv" {
			out[argv[i+1]] = argv[i+2]
		}
	}
	return out
}

package agent

// sandbox.go — bwrap execution sandbox for CTF attempts (docs/07 §2.5,
// docs/11 §3.6).
//
// Wiring model:
//   - SandboxConfig + Sandbox are OPTIONAL. A Worker / Planner / ChatAgent with no
//     SandboxResolver set (the default) behaves exactly as before. The server enables
//     the sandbox for CTF attempts through SetSandbox.
//   - Bash and the interactive-shell opener (shell_open) are rewritten in a
//     PreToolUse hook into "bwrap ... -- /bin/bash -c <cmd>", with the attempt
//     directory as the only writable bind and (optionally) the challenge files
//     directory bind-mounted read-only.
//   - Read/Write/Edit/MultiEdit/LS/Glob/Grep get a path jail in the same hook:
//     reads are allowed inside the attempt dir (rw) and the challenge dir (ro);
//     writes are allowed only inside the attempt dir. Symlink escapes are resolved
//     with EvalSymlinks before the containment check.
//   - Fail closed: a missing/unusable bwrap or an invalid config blocks Bash and
//     shell_open with an explicit error. There is no automatic fallback to the host.
//     Local debugging can explicitly disable the sandbox with SandboxConfig.Disabled
//     or ARTEX_SANDBOX_DISABLE=1.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/hook"
	"github.com/Autumn-27/norma/llm"
)

const (
	// SandboxDisableEnv is the explicit local-debug off-switch. Truthy values
	// (1/true/yes/on) disable every configured sandbox (agents fall back to the
	// pre-sandbox host behaviour). Unset/anything else leaves the config in force.
	SandboxDisableEnv = "ARTEX_SANDBOX_DISABLE"

	sandboxDefaultPATH = "/usr/local/bin:/usr/sbin:/usr/bin:/bin"
	sandboxShell       = "/bin/bash"
)

// sandboxSystemDirs are bind-mounted read-only into every sandbox. Existing
// entries only, so hosts without /lib64 (or similar) still work.
var sandboxSystemDirs = []string{"/usr", "/bin", "/lib", "/lib64", "/etc"}

// sandboxDefaultEnvNames are non-secret host variables forwarded into the
// sandbox. PATH/HOME/TMPDIR are always set explicitly (see sandboxEnv).
var sandboxDefaultEnvNames = []string{"TERM", "LANG", "LC_ALL", "LC_CTYPE", "TZ", "COLORTERM"}

// ErrBwrapUnavailable reports that the sandbox binary could not be located or
// run. Callers must treat it as fail-closed (never fall back to the host).
var ErrBwrapUnavailable = errors.New("bwrap 不可用")

// SandboxConfig describes the bwrap sandbox for one attempt/run. The zero value
// is inactive; set Enabled (the server does this for CTF attempts).
type SandboxConfig struct {
	// Enabled turns the sandbox on for runs resolving to this config. A nil
	// SandboxResolver (the default) and Enabled=false both leave the agent unchanged.
	Enabled bool
	// Disabled is an explicit local-debug off-switch (wins over Enabled). The
	// ARTEX_SANDBOX_DISABLE env var does the same globally.
	Disabled bool
	// WorkDir is the attempt working directory: the only read-write bind inside
	// the sandbox and the --chdir target. Empty means "use the agent run dir"
	// (filled in by resolveSandboxFor at run time).
	WorkDir string
	// ChallengeFilesDir, when non-empty, is bind-mounted read-only into the
	// sandbox and readable (never writable) by the file tools. It must exist.
	ChallengeFilesDir string
	// AllowNetwork keeps the host network namespace. Default false → --unshare-net.
	AllowNetwork bool
	// BwrapPath overrides the bwrap binary (default: resolved via PATH). A bare
	// name is looked up via PATH; a path is used as-is.
	BwrapPath string
	// EnvWhitelist names extra host environment variables to forward into the
	// sandbox (a small non-secret default set is always forwarded).
	EnvWhitelist []string
	// Env holds explicit "KEY=VALUE" entries passed via --setenv (they override
	// whitelisted values). Use it for values that must exist inside the sandbox
	// (e.g. a task proxy when AllowNetwork is on).
	Env []string
}

// Sandbox is an immutable sandbox configuration bound to a run directory.
type Sandbox struct {
	cfg SandboxConfig
}

// NewSandbox wraps a config. It does not touch the filesystem; validation and
// binary lookup happen at tool-call time so a broken sandbox fails closed
// instead of silently disappearing.
func NewSandbox(cfg SandboxConfig) *Sandbox { return &Sandbox{cfg: cfg} }

// SandboxResolver returns the sandbox for a task run, or nil for unsandboxed.
// It is read once per run so a server can enable the sandbox per attempt.
type SandboxResolver func(taskID int64) *Sandbox

// Active reports whether this sandbox should gate tool calls.
func (s *Sandbox) Active() bool {
	if s == nil || !s.cfg.Enabled || s.cfg.Disabled {
		return false
	}
	return !sandboxDisabledByEnv()
}

func sandboxDisabledByEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(SandboxDisableEnv))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// Config returns a copy of the sandbox configuration.
func (s *Sandbox) Config() SandboxConfig {
	if s == nil {
		return SandboxConfig{}
	}
	return s.cfg
}

// WorkDir returns the configured attempt work dir ("" when unset).
func (s *Sandbox) WorkDir() string {
	if s == nil {
		return ""
	}
	return s.cfg.WorkDir
}

// WithWorkDir returns a copy with WorkDir filled in at run time when the config
// left it empty. A configured WorkDir always wins.
func (s *Sandbox) WithWorkDir(dir string) *Sandbox {
	if s == nil {
		return nil
	}
	cp := *s
	if strings.TrimSpace(cp.cfg.WorkDir) == "" && strings.TrimSpace(dir) != "" {
		cp.cfg.WorkDir = dir
	}
	return &cp
}

// resolveSandboxFor resolves a per-task sandbox and fills in the run dir when
// the config left WorkDir empty. It deliberately does NOT require bwrap to be
// present: a broken sandbox must still install the hook so calls fail closed.
func resolveSandboxFor(fn SandboxResolver, taskID int64, fallbackWorkDir string) *Sandbox {
	if fn == nil {
		return nil
	}
	sb := fn(taskID)
	if sb == nil || !sb.Active() {
		return nil
	}
	return sb.WithWorkDir(fallbackWorkDir)
}

// Validate checks that the active sandbox config is usable (absolute existing
// work dir, valid challenge dir, usable bwrap). It returns nil when inactive.
func (s *Sandbox) Validate() error {
	if !s.Active() {
		return nil
	}
	if err := validateSandboxDir("attempt work dir", s.cfg.WorkDir); err != nil {
		return err
	}
	if s.cfg.ChallengeFilesDir != "" {
		if err := validateSandboxDir("challenge files dir", s.cfg.ChallengeFilesDir); err != nil {
			return err
		}
		workReal, err := resolveExisting(filepath.Clean(s.cfg.WorkDir))
		if err != nil {
			return fmt.Errorf("sandbox: 解析 attempt 目录失败: %w", err)
		}
		chReal, err := resolveExisting(filepath.Clean(s.cfg.ChallengeFilesDir))
		if err != nil {
			return fmt.Errorf("sandbox: 解析题目附件目录失败: %w", err)
		}
		// If challenge dir contains the attempt dir, the ro-bind of the challenge
		// dir would sit under (and conflict with) the rw-bind of the attempt dir.
		if workReal == chReal || pathWithin(chReal, workReal) {
			return fmt.Errorf("sandbox: 题目附件目录 %s 不能等于或包含 attempt 目录 %s", s.cfg.ChallengeFilesDir, s.cfg.WorkDir)
		}
	}
	return BwrapAvailable(s.cfg.BwrapPath)
}

func validateSandboxDir(label, dir string) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("sandbox: %s 为空", label)
	}
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("sandbox: %s 必须是绝对路径: %q", label, dir)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("sandbox: %s 不可用 %q: %w", label, dir, err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("sandbox: %s 不是目录: %q", label, dir)
	}
	return nil
}

// resolveBwrapPath locates the bwrap binary. Empty/given name → LookPath; a
// path (absolute or containing a separator) → checked executable file.
func resolveBwrapPath(configured string) (string, error) {
	configured = strings.TrimSpace(configured)
	if configured == "" {
		p, err := exec.LookPath("bwrap")
		if err != nil {
			return "", fmt.Errorf("%w: PATH 中找不到 bwrap: %v", ErrBwrapUnavailable, err)
		}
		return p, nil
	}
	if filepath.IsAbs(configured) || strings.ContainsRune(configured, filepath.Separator) {
		p := configured
		if !filepath.IsAbs(p) {
			abs, err := filepath.Abs(p)
			if err != nil {
				return "", fmt.Errorf("%w: %s: %v", ErrBwrapUnavailable, p, err)
			}
			p = abs
		}
		fi, err := os.Stat(p)
		if err != nil {
			return "", fmt.Errorf("%w: %s: %v", ErrBwrapUnavailable, p, err)
		}
		if fi.IsDir() || fi.Mode().Perm()&0o111 == 0 {
			return "", fmt.Errorf("%w: %s 不是可执行文件", ErrBwrapUnavailable, p)
		}
		return p, nil
	}
	p, err := exec.LookPath(configured)
	if err != nil {
		return "", fmt.Errorf("%w: PATH 中找不到 %s: %v", ErrBwrapUnavailable, configured, err)
	}
	return p, nil
}

// BwrapAvailable checks that bwrap can be located and runs "bwrap --version".
func BwrapAvailable(configuredPath string) error {
	p, err := resolveBwrapPath(configuredPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, p, "--version").CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%w: 执行 %s --version 失败: %v: %s", ErrBwrapUnavailable, p, err, msg)
		}
		return fmt.Errorf("%w: 执行 %s --version 失败: %v", ErrBwrapUnavailable, p, err)
	}
	return nil
}

// WrapBashArgv builds the bwrap argv for "cmd" running in "workDir" (an
// existing absolute directory). network=false adds --unshare-net.
func WrapBashArgv(workDir, cmd string, network bool) ([]string, error) {
	bwrap, err := resolveBwrapPath("")
	if err != nil {
		return nil, err
	}
	return bwrapOptions{
		bwrapPath:    bwrap,
		workDir:      workDir,
		command:      cmd,
		allowNetwork: network,
	}.argv()
}

// WrapBashArgv builds the sandboxed argv for this sandbox's configuration.
func (s *Sandbox) WrapBashArgv(cmd string) ([]string, error) { return s.argv(cmd) }

// WrapCommand returns a host-shell command string that runs "cmd" inside the
// sandbox (properly single-quoted). It is what the PreToolUse hook substitutes
// for Bash / shell_open commands.
func (s *Sandbox) WrapCommand(cmd string) (string, error) {
	argv, err := s.argv(cmd)
	if err != nil {
		return "", err
	}
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = shellQuoteArg(a)
	}
	return strings.Join(quoted, " "), nil
}

func (s *Sandbox) argv(cmd string) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("sandbox: nil")
	}
	if !s.Active() {
		return nil, fmt.Errorf("sandbox: 未启用")
	}
	bwrap, err := resolveBwrapPath(s.cfg.BwrapPath)
	if err != nil {
		return nil, err
	}
	return bwrapOptions{
		bwrapPath:    bwrap,
		workDir:      s.cfg.WorkDir,
		challengeDir: s.cfg.ChallengeFilesDir,
		command:      cmd,
		allowNetwork: s.cfg.AllowNetwork,
		envWhitelist: s.cfg.EnvWhitelist,
		env:          s.cfg.Env,
	}.argv()
}

type bwrapOptions struct {
	bwrapPath    string
	workDir      string
	challengeDir string
	command      string
	allowNetwork bool
	envWhitelist []string
	env          []string
}

func (o bwrapOptions) argv() ([]string, error) {
	if strings.TrimSpace(o.bwrapPath) == "" {
		return nil, fmt.Errorf("%w: bwrap 路径为空", ErrBwrapUnavailable)
	}
	if err := validateSandboxDir("attempt work dir", o.workDir); err != nil {
		return nil, err
	}
	workDir := filepath.Clean(o.workDir)
	argv := []string{o.bwrapPath, "--unshare-user-try"}
	for _, d := range sandboxSystemDirs {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			argv = append(argv, "--ro-bind", d, d)
		}
	}
	argv = append(argv, "--tmpfs", "/tmp", "--proc", "/proc", "--dev", "/dev", "--new-session")
	if !o.allowNetwork {
		argv = append(argv, "--unshare-net")
	}
	argv = append(argv, "--bind", workDir, workDir)
	if o.challengeDir != "" {
		if err := validateSandboxDir("challenge files dir", o.challengeDir); err != nil {
			return nil, err
		}
		ch := filepath.Clean(o.challengeDir)
		argv = append(argv, "--ro-bind", ch, ch)
	}
	argv = append(argv, "--chdir", workDir, "--clearenv")
	env, err := sandboxEnv(workDir, o.envWhitelist, o.env)
	if err != nil {
		return nil, err
	}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		argv = append(argv, "--setenv", k, v)
	}
	argv = append(argv, "--", sandboxShell, "-c", o.command)
	return argv, nil
}

// sandboxEnv builds the whitelisted environment passed via --setenv. It never
// inherits arbitrary host variables (bwrap runs with --clearenv): only
// PATH/HOME/TMPDIR, a small non-secret default set, explicitly whitelisted
// names, and config Env entries (highest precedence).
func sandboxEnv(workDir string, whitelist, extra []string) ([]string, error) {
	vals := map[string]string{
		"PATH":   sandboxDefaultPATH,
		"HOME":   workDir,
		"TMPDIR": "/tmp",
	}
	names := append(append([]string{}, sandboxDefaultEnvNames...), whitelist...)
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || strings.ContainsAny(name, "=\x00") {
			continue
		}
		if _, exists := vals[name]; exists {
			continue // PATH/HOME/TMPDIR stay as configured above
		}
		if v, ok := os.LookupEnv(name); ok {
			vals[name] = v
		}
	}
	for _, kv := range extra {
		k, v, ok := strings.Cut(kv, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || strings.ContainsAny(k, "=\x00") {
			return nil, fmt.Errorf("sandbox: 非法环境变量项 %q（需要 KEY=VALUE）", kv)
		}
		if strings.ContainsRune(v, 0) {
			return nil, fmt.Errorf("sandbox: 环境变量 %s 含 NUL 字节", k)
		}
		vals[k] = v
	}
	order := []string{"PATH", "HOME", "TMPDIR"}
	seen := map[string]bool{}
	var out []string
	for _, k := range order {
		if v, ok := vals[k]; ok {
			out = append(out, k+"="+v)
			seen[k] = true
		}
	}
	var rest []string
	for k := range vals {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		out = append(out, k+"="+vals[k])
	}
	return out, nil
}

// CheckPath is the file-tool path jail. Relative paths resolve against the
// attempt work dir (matching the SDK file tools). Reads are allowed inside the
// work dir and the challenge dir; writes only inside the work dir (the
// challenge dir is always read-only). Symlinks are resolved before containment
// is checked, so a symlink pointing outside the jail is denied.
func (s *Sandbox) CheckPath(raw string, write bool) error {
	if s == nil {
		return fmt.Errorf("sandbox: nil")
	}
	if err := validateSandboxDir("attempt work dir", s.cfg.WorkDir); err != nil {
		return err
	}
	p := strings.TrimSpace(raw)
	if p == "" {
		return fmt.Errorf("sandbox: 路径为空")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(s.cfg.WorkDir, p)
	}
	real, err := resolveExisting(filepath.Clean(p))
	if err != nil {
		return fmt.Errorf("sandbox: 解析路径 %q 失败: %w", raw, err)
	}
	workReal, err := resolveExisting(filepath.Clean(s.cfg.WorkDir))
	if err != nil {
		return fmt.Errorf("sandbox: 解析 attempt 目录失败: %w", err)
	}
	if s.cfg.ChallengeFilesDir != "" {
		chReal, err := resolveExisting(filepath.Clean(s.cfg.ChallengeFilesDir))
		if err != nil {
			return fmt.Errorf("sandbox: 解析题目附件目录失败: %w", err)
		}
		if pathWithin(chReal, real) {
			if write {
				return fmt.Errorf("sandbox: 题目附件目录只读，拒绝写入 %q", raw)
			}
			return nil
		}
	}
	if pathWithin(workReal, real) {
		return nil
	}
	return fmt.Errorf("sandbox: 路径 %q 越界（只允许 attempt 目录 %s%s）", raw, workReal, s.challengeNote())
}

func (s *Sandbox) challengeNote() string {
	if s.cfg.ChallengeFilesDir == "" {
		return ""
	}
	return " 与只读的题目附件目录 " + s.cfg.ChallengeFilesDir
}

// resolveExisting resolves symlinks for an existing path, or for the deepest
// existing ancestor of a not-yet-existing path (re-appending the remaining
// components). This catches symlinked directories that escape the jail when a
// new file is written through them.
func resolveExisting(p string) (string, error) {
	cur := filepath.Clean(p)
	var suffix []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			real, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", err
			}
			for i := len(suffix) - 1; i >= 0; i-- {
				real = filepath.Join(real, suffix[i])
			}
			return filepath.Clean(real), nil
		} else if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("找不到存在的上级目录: %q", p)
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

// pathWithin reports whether p is root or under root.
func pathWithin(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// shellQuoteArg single-quotes s for bash/sh when needed.
func shellQuoteArg(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_@%+=:,./-", r) {
			continue
		}
		safe = false
		break
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// preToolUse enforces the sandbox for one tool call: shell commands are
// rewritten to run inside bwrap; file tools are path-jailed; everything else is
// passed through untouched.
func (s *Sandbox) preToolUse(name string, input []byte) hook.Result {
	if s == nil || !s.Active() {
		return hook.Result{}
	}
	switch name {
	case "Bash", "shell_open":
		return s.rewriteShellCommand(name, input)
	case "Read":
		return s.checkHookPath(name, input, "file_path", false, false)
	case "Write", "Edit", "MultiEdit":
		return s.checkHookPath(name, input, "file_path", true, false)
	case "LS", "Glob", "Grep":
		return s.checkHookPath(name, input, "path", false, true)
	default:
		return hook.Result{}
	}
}

func (s *Sandbox) rewriteShellCommand(tool string, input []byte) hook.Result {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(input, &obj); err != nil {
		return hook.Result{Decision: "block", Message: fmt.Sprintf("sandbox: %s 输入非法: %v", tool, err)}
	}
	var cmd string
	if raw, ok := obj["command"]; ok {
		if err := json.Unmarshal(raw, &cmd); err != nil {
			return hook.Result{Decision: "block", Message: fmt.Sprintf("sandbox: %s 的 command 不是字符串", tool)}
		}
	}
	if strings.TrimSpace(cmd) == "" {
		return hook.Result{} // let the tool report its own "command is required"
	}
	wrapped, err := s.WrapCommand(cmd)
	if err != nil {
		return hook.Result{Decision: "block", Message: fmt.Sprintf(
			"sandbox: 拒绝执行 %s：bwrap 沙箱不可用或配置无效（fail closed，不回退宿主）: %v", tool, err)}
	}
	enc, err := json.Marshal(wrapped)
	if err != nil {
		return hook.Result{Decision: "block", Message: fmt.Sprintf("sandbox: 编码沙箱命令失败: %v", err)}
	}
	obj["command"] = enc
	updated, err := json.Marshal(obj)
	if err != nil {
		return hook.Result{Decision: "block", Message: fmt.Sprintf("sandbox: 重写 %s 输入失败: %v", tool, err)}
	}
	return hook.Result{UpdatedInput: updated}
}

func (s *Sandbox) checkHookPath(tool string, input []byte, field string, write, allowEmpty bool) hook.Result {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(input, &obj); err != nil {
		return hook.Result{Decision: "block", Message: fmt.Sprintf("sandbox: %s 输入非法: %v", tool, err)}
	}
	var p string
	if raw, ok := obj[field]; ok {
		if err := json.Unmarshal(raw, &p); err != nil {
			return hook.Result{Decision: "block", Message: fmt.Sprintf("sandbox: %s 的 %s 不是字符串", tool, field)}
		}
	}
	if strings.TrimSpace(p) == "" {
		if allowEmpty {
			return hook.Result{} // default = working dir, which is the attempt dir
		}
		return hook.Result{Decision: "block", Message: fmt.Sprintf("sandbox: %s 缺少路径参数 %s", tool, field)}
	}
	if err := s.CheckPath(p, write); err != nil {
		return hook.Result{Decision: "block", Message: fmt.Sprintf("sandbox: 拒绝 %s: %v", tool, err)}
	}
	return hook.Result{}
}

// WithSandboxHook composes the sandbox PreToolUse gate with an existing hook
// runner (e.g. guard.Guard.Hooks()). The base runner runs first on the ORIGINAL
// tool input (so guard/intercept rules see the command as the model wrote it),
// then the sandbox rewrites or blocks. A base block always wins; base
// PostToolUse/Stop semantics are delegated unchanged.
//
// Returns base unchanged when sb is nil/inactive (zero behaviour change).
func WithSandboxHook(base harness.HookRunner, sb *Sandbox) harness.HookRunner {
	if sb == nil || !sb.Active() {
		return base
	}
	if isNilHookRunner(base) {
		base = nil
	}
	return &sandboxHookRunner{base: base, sb: sb}
}

func isNilHookRunner(h harness.HookRunner) bool {
	if h == nil {
		return true
	}
	v := reflect.ValueOf(h)
	switch v.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func:
		return v.IsNil()
	}
	return false
}

type sandboxHookRunner struct {
	base harness.HookRunner
	sb   *Sandbox
}

var _ harness.HookRunner = (*sandboxHookRunner)(nil)

func (h *sandboxHookRunner) PreToolUse(ctx context.Context, name string, input []byte) (bool, string, []byte) {
	cur := input
	var baseUpdated []byte
	if h.base != nil {
		block, msg, updated := h.base.PreToolUse(ctx, name, input)
		if block {
			return true, msg, nil
		}
		if len(updated) > 0 {
			cur = updated
			baseUpdated = updated
		}
	}
	res := h.sb.preToolUse(name, cur)
	if res.Decision == "block" {
		return true, res.Message, nil
	}
	if len(res.UpdatedInput) > 0 {
		return false, "", res.UpdatedInput
	}
	if len(baseUpdated) > 0 {
		return false, "", baseUpdated
	}
	return false, "", nil
}

func (h *sandboxHookRunner) PostToolUse(ctx context.Context, name string, input, result []byte, isErr bool) {
	if h.base != nil {
		h.base.PostToolUse(ctx, name, input, result, isErr)
	}
}

func (h *sandboxHookRunner) Stop(ctx context.Context, messages []llm.Message) (bool, []string, string) {
	if h.base != nil {
		return h.base.Stop(ctx, messages)
	}
	return false, nil, ""
}

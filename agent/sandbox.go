package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/artex/landlock"
	"github.com/Autumn-27/artex/sandbox"
	actool "github.com/Autumn-27/norma/tool"
)

// SandboxExecutor carries process-wide egress-policy state for the local
// execution path: infrastructure hard-deny CIDRs (NeverCIDRs) and the cached
// set discovered from them.
type SandboxExecutor struct {
	// NeverCIDRs optionally seeds infrastructure hard-deny CIDRs known to the
	// panel.
	NeverCIDRs []string

	neverMu     sync.Mutex
	neverCached []netip.Prefix
}

// UpdateNeverCIDRs replaces the cached infrastructure hard-deny prefixes when
// cidrs contains at least one valid CIDR/IP entry. Empty or unparseable lists
// preserve any previously cached prefixes so transient lookup failures never
// weaken panel egress enforcement.
func (ex *SandboxExecutor) UpdateNeverCIDRs(cidrs []string) {
	if ex == nil {
		return
	}
	parsed := parseNeverPrefixes(cidrs)
	if len(parsed) == 0 {
		return
	}
	ex.neverMu.Lock()
	ex.neverCached = parsed
	ex.neverMu.Unlock()
}

// NeverPrefixes returns the infrastructure hard-deny prefixes configured on ex.
func (ex *SandboxExecutor) NeverPrefixes() []netip.Prefix {
	if ex == nil {
		return nil
	}
	ex.neverMu.Lock()
	cached := slices.Clone(ex.neverCached)
	ex.neverMu.Unlock()
	out := parseNeverPrefixes(ex.NeverCIDRs)
	for _, pfx := range cached {
		out = appendUniquePrefix(out, pfx)
	}
	return out
}

var activeSandboxExecutor atomic.Pointer[SandboxExecutor]

// SetSandboxExecutor installs (or clears when nil) the process-wide egress
// policy state.
func SetSandboxExecutor(ex *SandboxExecutor) {
	activeSandboxExecutor.Store(ex)
}

// CurrentSandboxExecutor returns the installed egress policy state, if any.
func CurrentSandboxExecutor() *SandboxExecutor {
	return activeSandboxExecutor.Load()
}

// SandboxRunInfo carries per-task egress metadata on context.Context.
type SandboxRunInfo struct {
	TaskID       string
	TaskDir      string // panel host path for /app/data/tasks/<id>
	AuditLogPath string // optional explicit path for egress.jsonl (defaults to ARTEX_AUDIT_ROOT/<id>/egress.jsonl or <dataDir>/egress-audit/<id>/egress.jsonl)
	ScopeDomains []string
	ScopeCIDRs   []string
	// ResolveScope, when non-nil, refreshes ScopeDomains and ScopeCIDRs on each
	// policy check so operator scope approvals and revocations apply
	// immediately inside an already-running intent or round.
	ResolveScope func() (domains, cidrs []string)
	// RefreshScope reads approved scope before subsequent commands and dials.
	RefreshScope func(context.Context) ([]string, []string, error)
	// PinPathGrants reads and protects live approvals during a direct
	// dispatch. No callback means base policy only. Never cache these rights.
	PinPathGrants func(context.Context) ([]sandbox.PathGrant, func(), error)
	// ReviewPathAccess asks the configured LLM fallback judge whether a
	// path_access request may be auto-approved. nil, disabled, or any non-allow
	// verdict leaves the request pending for an operator.
	ReviewPathAccess func(context.Context, string, json.RawMessage) (intercept.Decision, bool)
	// PathAccessReviewCurrent verifies inside the settlement transaction that
	// the judge configuration and model profile which produced an automatic
	// allow are still enabled and unchanged, locking them until commit. nil,
	// false or an error declines the automatic approval for an operator.
	PathAccessReviewCurrent func(context.Context, *sql.Tx, intercept.Decision) (bool, error)
	// NetworkAccessRules only checks declarations. Existing target gates still enforce block rules.
	NetworkAccessRules NetworkAccessRuleReader
	// ResolveDeny, when non-nil, refreshes DenyRules on each policy check, so a
	// block rule saved mid-task applies to calls already in flight instead of
	// waiting for a new run. An error means the rules could not be read: the
	// run info is then unavailable, never the last rules read and never an
	// empty list.
	ResolveDeny func(context.Context) ([]sandbox.DenyRule, error)
	// DenyRules are the block rules layered over the allowlists.
	DenyRules []sandbox.DenyRule
	// NeverCIDRs are additional infrastructure hard-deny CIDRs that override
	// ScopeCIDRs on panel-side egress checks.
	NeverCIDRs []string
	// WorkerMemoryProfile carries the task's immutable worker memory profile.
	WorkerMemoryProfile sandbox.WorkerMemoryProfile
}

type sandboxCtxKey struct{}

// WithSandboxRunInfo attaches per-task egress metadata to ctx.
func WithSandboxRunInfo(ctx context.Context, info SandboxRunInfo) context.Context {
	return context.WithValue(ctx, sandboxCtxKey{}, info)
}

// CurrentSandboxRunInfo never falls back to a stale grant after a refresh error.
func CurrentSandboxRunInfo(ctx context.Context) (SandboxRunInfo, error) {
	info, ok := SandboxRunInfoFromContext(ctx)
	if !ok {
		return info, errors.New("missing task sandbox context")
	}
	if info.RefreshScope != nil {
		var err error
		info.ScopeDomains, info.ScopeCIDRs, err = info.RefreshScope(ctx)
		if err != nil {
			return SandboxRunInfo{}, fmt.Errorf("NETWORK_POLICY_UNAVAILABLE: cannot read task scope: %w", err)
		}
	} else if info.ResolveScope != nil {
		info.ScopeDomains, info.ScopeCIDRs = info.ResolveScope()
	}
	// Block rules refresh on the same path as scope, so a rule saved while a
	// task is running applies to the next policy check instead of the next run.
	if info.ResolveDeny != nil {
		deny, err := info.ResolveDeny(ctx)
		if err != nil {
			return SandboxRunInfo{}, fmt.Errorf("NETWORK_POLICY_UNAVAILABLE: cannot read block rules: %w", err)
		}
		info.DenyRules = deny
	}
	return info, nil
}

// SandboxRunInfoFromContext retrieves per-task egress metadata from ctx.
func SandboxRunInfoFromContext(ctx context.Context) (SandboxRunInfo, bool) {
	if ctx == nil {
		return SandboxRunInfo{}, false
	}
	v, ok := ctx.Value(sandboxCtxKey{}).(SandboxRunInfo)
	return v, ok && v.TaskID != ""
}

// ResolveSandboxRunInfo retrieves per-task egress metadata from ctx and, when
// either scope callback is set, refreshes ScopeDomains and ScopeCIDRs.
// RefreshScope takes precedence and a read error never returns stale grants.
func ResolveSandboxRunInfo(ctx context.Context) (SandboxRunInfo, bool) {
	info, err := CurrentSandboxRunInfo(ctx)
	return info, err == nil
}

func inheritSandboxRunInfo(ctx, fallback context.Context) context.Context {
	if _, ok := SandboxRunInfoFromContext(ctx); ok {
		return ctx
	}
	if info, ok := SandboxRunInfoFromContext(fallback); ok {
		return context.WithValue(ctx, sandboxCtxKey{}, info)
	}
	return ctx
}

// panelDialToolName normalizes a panel tool name into the strict lowercase
// X-Artex-Tool token recorded in egress.jsonl as "panel-<tool>".
func panelDialToolName(toolName string) string {
	switch strings.TrimSpace(toolName) {
	case "RawHTTP", "rawhttp":
		return "rawhttp"
	case "RaceHTTP", "racehttp":
		return "racehttp"
	case "DesyncProbe", "desync_probe":
		return "desync_probe"
	case "WAFDifferential", "waf_differential":
		return "waf_differential"
	case "AuthMatrix", "auth_matrix":
		return "auth_matrix"
	case "WebFetch", "webfetch":
		return "webfetch"
	}
	s := strings.ToLower(strings.TrimSpace(toolName))
	s = strings.ReplaceAll(s, " ", "_")
	return sanitizePanelDialTool(s)
}

// sanitizePanelDialTool validates an X-Artex-Tool header value against the
// strict lowercase pattern [a-z0-9_-]{1,32}. Invalid or empty values fall back
// to "panel" so untrusted input can never pollute the audit log.
func sanitizePanelDialTool(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
			if b.Len() == 32 {
				break
			}
		} else {
			b.Reset()
			break
		}
	}
	if b.Len() == 0 {
		return "panel"
	}
	return b.String()
}

func panelDialProtocol(toolName string) string {
	tool := sanitizePanelDialTool(panelDialToolName(toolName))
	if tool == "panel" {
		return "panel"
	}
	return "panel-" + tool
}

func sandboxCheckURL(ctx context.Context, pol *sandbox.EgressPolicy, rawURL, auditTool string) error {
	proto := panelDialProtocol(auditTool)
	return pol.CheckURLProtocol(ctx, rawURL, proto)
}

var (
	panelIPv4Loopback = netip.MustParsePrefix("127.0.0.0/8")
	panelIPv6Loopback = netip.MustParsePrefix("::1/128")
)

// panelCommonNeverPrefixes returns sandbox.CommonNeverPrefixes() excluding the
// bare loopback prefixes (127.0.0.0/8, ::1/128). Broad scopes such as 0.0.0.0/0
// and ::/0 still cannot open loopback (sandbox.EgressPolicy requires an
// explicit loopback scope CIDR), preserving explicit 127.0.0.1/32 and ::1/128
// test seams.
func panelCommonNeverPrefixes() []netip.Prefix {
	common := sandbox.CommonNeverPrefixes()
	out := make([]netip.Prefix, 0, len(common))
	for _, pfx := range common {
		m := pfx.Masked()
		if m == panelIPv4Loopback || m == panelIPv6Loopback {
			continue
		}
		out = appendUniquePrefix(out, m)
	}
	return out
}

func parseNeverPrefix(raw string) (netip.Prefix, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Prefix{}, false
	}
	var pfx netip.Prefix
	if strings.IndexByte(s, '/') >= 0 {
		var err error
		pfx, err = netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, false
		}
	} else {
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return netip.Prefix{}, false
		}
		addr = addr.Unmap().WithZone("")
		pfx = netip.PrefixFrom(addr, addr.BitLen())
	}
	addr := pfx.Addr().WithZone("")
	// Only unmap strictly narrower IPv4-mapped IPv6 prefixes (bits > 96);
	// unmapping ::ffff:0:0/96 would produce 0.0.0.0/0 and block all IPv4.
	if addr.Is4In6() && pfx.Bits() > 96 {
		pfx = netip.PrefixFrom(addr.Unmap(), pfx.Bits()-96)
	} else {
		pfx = netip.PrefixFrom(addr, pfx.Bits())
	}
	return pfx.Masked(), true
}

func parseNeverPrefixes(raw []string) []netip.Prefix {
	if len(raw) == 0 {
		return nil
	}
	out := make([]netip.Prefix, 0, len(raw))
	for _, s := range raw {
		if pfx, ok := parseNeverPrefix(s); ok {
			out = appendUniquePrefix(out, pfx)
		}
	}
	return out
}

func appendUniquePrefix(dst []netip.Prefix, pfx netip.Prefix) []netip.Prefix {
	if slices.Contains(dst, pfx) {
		return dst
	}
	return append(dst, pfx)
}

func sandboxNeverPrefixes(info SandboxRunInfo) []netip.Prefix {
	out := panelCommonNeverPrefixes()
	if ex := activeSandboxExecutor.Load(); ex != nil {
		for _, pfx := range ex.NeverPrefixes() {
			out = appendUniquePrefix(out, pfx)
		}
	}
	for _, pfx := range parseNeverPrefixes(info.NeverCIDRs) {
		out = appendUniquePrefix(out, pfx)
	}
	return out
}

// panelAuditLogCache caches shared per-task append-mode *sandbox.EgressLogger
// instances so concurrent panel dials serialize writes to the same task's
// egress.jsonl while holding zero file descriptors at rest and bounding cache
// memory strictly to panelAuditCacheMax entries.
const panelAuditCacheMax = 64

type panelAuditCacheEntry struct {
	logger   *sandbox.EgressLogger
	lastUsed time.Time
}

var (
	panelAuditCacheMu sync.Mutex
	panelAuditCache   = make(map[string]*panelAuditCacheEntry)
)

func panelAuditLogPath(info SandboxRunInfo) string {
	taskID := strings.TrimSpace(info.TaskID)
	if taskID == "" || sandbox.ValidateTaskID(taskID) != nil {
		return ""
	}
	if p := strings.TrimSpace(info.AuditLogPath); p != "" {
		return filepath.Clean(p)
	}
	if root := strings.TrimSpace(os.Getenv(sandbox.EnvAuditRoot)); root != "" {
		return filepath.Join(filepath.Clean(root), taskID, "egress.jsonl")
	}
	if taskDir := strings.TrimSpace(info.TaskDir); taskDir != "" {
		clean := filepath.Clean(taskDir)
		parent := filepath.Dir(clean)
		if filepath.Base(parent) == "tasks" {
			dataDir := filepath.Dir(parent)
			if fi, err := os.Stat(dataDir); err == nil && fi.IsDir() {
				return filepath.Join(dataDir, "egress-audit", taskID, "egress.jsonl")
			}
		}
	}
	return ""
}

func panelAuditLoggerFor(info SandboxRunInfo) *sandbox.EgressLogger {
	logPath := panelAuditLogPath(info)
	if logPath == "" {
		return nil
	}
	taskID := strings.TrimSpace(info.TaskID)
	key := taskID + "\x00" + logPath
	now := time.Now()
	panelAuditCacheMu.Lock()
	defer panelAuditCacheMu.Unlock()
	if e, ok := panelAuditCache[key]; ok {
		e.lastUsed = now
		return e.logger
	}
	if len(panelAuditCache) >= panelAuditCacheMax {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range panelAuditCache {
			if oldestKey == "" || v.lastUsed.Before(oldestTime) {
				oldestKey, oldestTime = k, v.lastUsed
			}
		}
		if oldestKey != "" {
			panelAuditCache[oldestKey].logger.Close()
			delete(panelAuditCache, oldestKey)
		}
	}
	l := sandbox.NewAppendEgressLogger(taskID, logPath, io.Discard)
	panelAuditCache[key] = &panelAuditCacheEntry{logger: l, lastUsed: now}
	return l
}

// auditedPanelConn counts bytes read and written on a direct/local panel dial
// and logs one structured allow entry to the task's egress.jsonl upon Close.
type auditedPanelConn struct {
	net.Conn
	bytes     atomic.Int64
	closeOnce sync.Once
	onClose   func(totalBytes int64)
}

func wrapAuditedPanelConn(conn net.Conn, pol *sandbox.EgressPolicy, host string, port int, resolvedIP, protocol string) net.Conn {
	if conn == nil || pol == nil || pol.Logger == nil {
		return conn
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	return &auditedPanelConn{
		Conn: conn,
		onClose: func(n int64) {
			pol.LogDecision(host, port, resolvedIP, protocol, "allow", n)
		},
	}
}

func (c *auditedPanelConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.bytes.Add(int64(n))
	}
	return n, err
}

func (c *auditedPanelConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.bytes.Add(int64(n))
	}
	return n, err
}

func (c *auditedPanelConn) Close() error {
	err := c.Conn.Close()
	c.closeOnce.Do(func() {
		if c.onClose != nil {
			c.onClose(c.bytes.Load())
		}
	})
	return err
}

func (c *auditedPanelConn) CloseWrite() error {
	if hc, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return hc.CloseWrite()
	}
	return nil
}

// SandboxEgressPolicy is the task's sandbox.EgressPolicy for ctx: the scope
// domains and CIDRs of the run, or, when they do not parse or the run carries
// none, a policy that allows nothing. A block rule that cannot be parsed must
// not widen egress: an empty policy allows nothing.
func SandboxEgressPolicy(ctx context.Context) *sandbox.EgressPolicy {
	info, _ := SandboxRunInfoFromContext(ctx)
	logger := panelAuditLoggerFor(info)
	pol, err := sandbox.NewEgressPolicy(info.TaskID, info.ScopeDomains, info.ScopeCIDRs, logger)
	if err != nil {
		pol, _ = sandbox.NewEgressPolicy(info.TaskID, nil, nil, logger)
	} else if err := pol.SetDeny(info.DenyRules); err != nil {
		pol, _ = sandbox.NewEgressPolicy(info.TaskID, nil, nil, logger)
	}
	pol.Never = sandboxNeverPrefixes(info)
	dynamicScope := info.RefreshScope != nil || info.ResolveScope != nil || info.ResolveDeny != nil
	if dynamicScope {
		pol.Reload = func(reloadCtx context.Context) (*sandbox.EgressPolicy, error) {
			if reloadCtx == nil {
				reloadCtx = context.Background()
			}
			fresh, err := CurrentSandboxRunInfo(context.WithValue(reloadCtx, sandboxCtxKey{}, info))
			if err != nil {
				return nil, err
			}
			freshLogger := panelAuditLoggerFor(fresh)
			current, err := sandbox.NewEgressPolicy(fresh.TaskID, fresh.ScopeDomains, fresh.ScopeCIDRs, freshLogger)
			if err != nil {
				return nil, err
			}
			if err := current.SetDeny(fresh.DenyRules); err != nil {
				// A refresh must carry the block rules too: without this a policy
				// rebuilt mid-task would silently drop every block rule it had.
				return nil, fmt.Errorf("refresh deny rules: %w", err)
			}
			current.Never = sandboxNeverPrefixes(fresh)
			return current, nil
		}
	}
	return pol
}

// RecordingProxyPin is the upstream pin callback of the recording proxy
// (traffic.Traffic.PinUpstream). taskID attributes every exchange recorded on
// the pinned connection ("" when unknown). dial checks target and opens the
// address it approves with open, the proxy's own way out of this host (its
// global egress proxy when one is set). release ends the pin.
type RecordingProxyPin func(ctx context.Context, local net.Addr, taskID string, dial func(ctx context.Context, network, target string, open func(ctx context.Context, network, addr string) (net.Conn, error)) (net.Conn, error)) (release func(), err error)

// RecordingProxyTaskURL mints a per-task HMAC-attributed proxy URL for
// non-sandbox connections to the recording proxy (traffic.Traffic.TaskProxyURL).
type RecordingProxyTaskURL func(rawURL, taskID string, paced bool) string

// RecordingProxyPanelURL mints an internal loopback panel proxy URL for
// unattributed panel callers (traffic.Traffic.PanelProxyURL).
type RecordingProxyPanelURL func() string

// recordingProxy is the traffic recording proxy registered by
// SetSandboxRecordingProxy: its host:port and its pin, so the proxy's own
// upstream dials are handed to the task egress policy.
type recordingProxyRegistration struct {
	hop string
	pin RecordingProxyPin
}

var (
	recordingProxy         atomic.Pointer[recordingProxyRegistration]
	recordingProxyTaskURL  atomic.Pointer[RecordingProxyTaskURL]
	recordingProxyPanelURL atomic.Pointer[RecordingProxyPanelURL]
)

// SetSandboxRecordingProxy registers the address of the panel's traffic
// recording proxy (traffic.ProxyAddr, "http://127.0.0.1:8788" by default) and
// its pin. "" or a nil pin clears the registration: without a pin there is no
// hop.
func SetSandboxRecordingProxy(proxyURL string, pin RecordingProxyPin) {
	recordingProxy.Store(&recordingProxyRegistration{hop: proxyHostPort(proxyURL), pin: pin})
	if proxyURL == "" || pin == nil {
		recordingProxyTaskURL.Store(nil)
		recordingProxyPanelURL.Store(nil)
	}
}

// SetRecordingProxyTaskURL registers the callback that mints per-task
// authenticated proxy URLs for non-sandbox connections to the recording proxy.
// Passing nil clears the registration.
func SetRecordingProxyTaskURL(fn RecordingProxyTaskURL) {
	if fn == nil {
		recordingProxyTaskURL.Store(nil)
		return
	}
	recordingProxyTaskURL.Store(&fn)
}

// SetRecordingProxyPanelURL registers the callback that mints internal panel
// authenticated proxy URLs for loopback callers without a task id.
// Passing nil clears the registration.
func SetRecordingProxyPanelURL(fn RecordingProxyPanelURL) {
	if fn == nil {
		recordingProxyPanelURL.Store(nil)
		return
	}
	recordingProxyPanelURL.Store(&fn)
}

// RecordingProxyPanelURLFor returns the signed internal panel proxy URL when
// proxyURL matches the registered recording proxy and a panel URL signer is
// registered; otherwise it returns proxyURL unchanged.
func RecordingProxyPanelURLFor(proxyURL string) string {
	if SandboxProxyHop(proxyURL) == "" {
		return proxyURL
	}
	fn := recordingProxyPanelURL.Load()
	if fn == nil || *fn == nil {
		return proxyURL
	}
	if signed := (*fn)(); signed != "" {
		return signed
	}
	return proxyURL
}

// recordingProxyHopFor returns the registered recording proxy's host:port when
// proxy targets that proxy, accepting either an unsigned address or one
// already carrying internal recording-proxy userinfo (artex-task, artex-panel,
// artex-pace). Arbitrary third-party userinfo is still rejected.
func recordingProxyHopFor(proxy string) string {
	reg := recordingProxy.Load()
	if reg == nil || reg.hop == "" || reg.pin == nil {
		return ""
	}
	if hop := proxyHostPort(proxy); hop == reg.hop {
		return hop
	}
	raw := strings.TrimSpace(proxy)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "http") || u.User == nil || u.Hostname() == "" || u.Port() == "" {
		return ""
	}
	switch u.User.Username() {
	case "artex-task", "artex-panel", "artex-pace":
	default:
		return ""
	}
	if hop := net.JoinHostPort(u.Hostname(), u.Port()); hop == reg.hop {
		return hop
	}
	return ""
}

// RecordingProxyPinnedDialContext wraps baseDial so connections targeting the
// registered recording proxy are pinned via PinUpstream. Context metadata such
// as traffic.WithCustomToolRedaction and task attribution is propagated
// directly into the recording proxy's per-connection route while targets are
// still dialed through open (respecting any global egress proxy).
func RecordingProxyPinnedDialContext(proxyURL string, baseDial func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context, network, addr string) (net.Conn, error) {
	hop := recordingProxyHopFor(proxyURL)
	if baseDial == nil {
		baseDial = (&net.Dialer{}).DialContext
	}
	if hop == "" {
		return baseDial
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != hop {
			return baseDial(ctx, network, addr)
		}
		reg := recordingProxy.Load()
		if reg == nil || reg.pin == nil || reg.hop != hop {
			return nil, fmt.Errorf("recording proxy %s cannot pin its upstream connections", hop)
		}
		conn, err := baseDial(ctx, network, hop)
		if err != nil {
			return nil, err
		}
		taskID := recordingProxyTaskID(ctx, nil)
		release, err := reg.pin(ctx, conn.LocalAddr(), taskID, func(legCtx context.Context, network, target string, open func(ctx context.Context, network, addr string) (net.Conn, error)) (net.Conn, error) {
			return open(legCtx, network, target)
		})
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		pinned := &pinnedHopConn{Conn: conn, release: release}
		return pinned, nil
	}
}

// RecordingProxyTaskURLFor returns proxyURL carrying per-task attribution
// credentials when proxyURL matches the registered recording proxy, taskID is
// non-empty, and a task URL signer is registered. For unpaced callers with an
// empty taskID it falls back to RecordingProxyPanelURLFor when a panel URL
// signer is registered; otherwise it returns proxyURL unchanged.
func RecordingProxyTaskURLFor(proxyURL, taskID string, paced bool) string {
	taskID = strings.TrimSpace(taskID)
	if SandboxProxyHop(proxyURL) == "" {
		return proxyURL
	}
	if taskID == "" {
		if !paced {
			return RecordingProxyPanelURLFor(proxyURL)
		}
		return proxyURL
	}
	fn := recordingProxyTaskURL.Load()
	if fn == nil || *fn == nil {
		return proxyURL
	}
	return (*fn)(proxyURL, taskID, paced)
}

// recordingProxyTaskID extracts the owning task id for traffic attribution from
// ctx (TrafficTaskID, RunInfo, TargetScope, SandboxRunInfo) or falls back to policy.TaskID.
func recordingProxyTaskID(ctx context.Context, policy *sandbox.EgressPolicy) string {
	if ctx != nil {
		if id := TrafficTaskIDFrom(ctx); id != "" {
			return id
		}
		if ri := RunInfoFrom(ctx); ri.TaskID > 0 {
			return strconv.FormatInt(ri.TaskID, 10)
		}
		if scope, ok := intercept.TargetScopeFromContext(ctx); ok {
			if id := strings.TrimSpace(scope.TaskID); id != "" {
				return id
			}
		}
		if info, ok := SandboxRunInfoFromContext(ctx); ok {
			if id := strings.TrimSpace(info.TaskID); id != "" {
				return id
			}
		}
	}
	if policy != nil {
		if id := strings.TrimSpace(policy.TaskID); id != "" {
			return id
		}
	}
	return ""
}

// SandboxProxyHop returns the host:port the dialer opens as a proxy hop for a
// tool whose transport uses proxy: proxy's own address when it is the
// registered recording proxy (unsigned or carrying internal recording-proxy
// userinfo), "" for any other proxy, third-party credentials, or none.
func SandboxProxyHop(proxy string) string {
	return recordingProxyHopFor(proxy)
}

// dialRecordingProxyHop opens the recording proxy for a panel tool and pins
// the connection: every upstream connection the proxy opens for it is dialled
// by the policy policyFn returns at that time. Without a registered pin for hop
// the dial is refused, so a tool never reaches a proxy that would dial
// unchecked.
func dialRecordingProxyHop(ctx context.Context, label string, policy *sandbox.EgressPolicy, policyFn func(context.Context) *sandbox.EgressPolicy, hop string, scoped bool, network string, baseDial func(ctx context.Context, network, addr string) (net.Conn, error)) (net.Conn, error) {
	reg := recordingProxy.Load()
	if reg == nil || reg.pin == nil || reg.hop != hop {
		return nil, fmt.Errorf("sandbox %s blocked: the recording proxy %s cannot pin its upstream connections", label, hop)
	}
	if baseDial == nil {
		baseDial = (&net.Dialer{}).DialContext
	}
	conn, err := baseDial(ctx, network, hop)
	if err != nil {
		return nil, err
	}
	values := context.WithoutCancel(ctx)
	taskID := recordingProxyTaskID(ctx, policy)
	release, err := reg.pin(ctx, conn.LocalAddr(), taskID, func(legCtx context.Context, network, target string, open func(ctx context.Context, network, addr string) (net.Conn, error)) (net.Conn, error) {
		dialCtx, cancel := context.WithCancel(values)
		defer cancel()
		defer context.AfterFunc(legCtx, cancel)()
		return sandboxScopeDialContextDynamicScoped(label, policyFn, "", scoped, open)(dialCtx, network, target)
	})
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("sandbox %s blocked: %w", label, err)
	}
	return &pinnedHopConn{Conn: conn, release: release}, nil
}

// pinnedHopConn ends the upstream pin of a recording proxy connection when
// the connection closes.
type pinnedHopConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *pinnedHopConn) Close() error {
	c.once.Do(c.release)
	return c.Conn.Close()
}

// proxyHostPort is the host:port net/http dials for an http proxy URL (a bare
// host:port is read as http), or "" when raw is empty, is not http, carries
// credentials or names no port.
func proxyHostPort(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "http") || u.User != nil || u.Hostname() == "" || u.Port() == "" {
		return ""
	}
	return net.JoinHostPort(u.Hostname(), u.Port())
}

// SandboxScopeDialContext wraps baseDial so every TCP connection a panel tool
// makes validates and pins the target IP via the task's sandbox.EgressPolicy
// (blocking non-scope IPs, IMDS, loopback, RFC1918, and IPv6). It sees each hop
// on a direct connection; through a proxy it only sees the proxy, and
// SandboxScopeWebFetch checks the hop. label names the tool in a refusal.
func SandboxScopeDialContext(label string, policy *sandbox.EgressPolicy, baseDial func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return SandboxScopeDialContextVia(label, policy, "", baseDial)
}

// SandboxScopeDialContextVia is SandboxScopeDialContext for a transport whose
// proxy is hop (SandboxProxyHop): a connection to exactly hop is opened through
// baseDial as a pinned proxy hop (dialRecordingProxyHop), every other one is
// checked as before.
func SandboxScopeDialContextVia(label string, policy *sandbox.EgressPolicy, hop string, baseDial func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return sandboxScopeDialContextDynamic(label, func(context.Context) *sandbox.EgressPolicy { return policy }, hop, baseDial)
}

func sandboxScopeDialContextDynamic(label string, policyFn func(context.Context) *sandbox.EgressPolicy, hop string, baseDial func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return sandboxScopeDialContextDynamicScoped(label, policyFn, hop, false, baseDial)
}

func sandboxScopeDialContextDynamicScoped(label string, policyFn func(context.Context) *sandbox.EgressPolicy, hop string, scoped bool, baseDial func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		var policy *sandbox.EgressPolicy
		if policyFn != nil {
			policy = policyFn(ctx)
		}
		if policy == nil {
			return nil, fmt.Errorf("sandbox %s blocked: missing task egress policy", label)
		}
		if hop != "" && addr == hop {
			// The recording proxy itself, not a target: the proxy connects to
			// the target, and the pin makes that connection one of policy's.
			return dialRecordingProxyHop(ctx, label, policy, policyFn, hop, scoped, network, baseDial)
		}
		host, portStr, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("sandbox %s blocked invalid target %q: %w", label, addr, err)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			return nil, fmt.Errorf("sandbox %s blocked invalid port %q", label, portStr)
		}
		proto := panelDialProtocol(label)
		pinnedIP, err := policy.ResolveAndCheckPort(ctx, host, port)
		if err != nil {
			ipStr := ""
			if pinnedIP.IsValid() {
				ipStr = pinnedIP.String()
			}
			policy.LogDecision(host, port, ipStr, proto, sandbox.EgressDenyDecision(err), 0)
			return nil, fmt.Errorf("sandbox %s blocked: %w", label, err)
		}
		pinnedAddr := net.JoinHostPort(pinnedIP.String(), strconv.Itoa(port))
		// Record the real hostname this already-validated address stands for,
		// so a target-identity gate further down the dial (intercept.PinnedDialer)
		// checks and pins the connection on the hostname an operator actually
		// approves, instead of only ever seeing the resolved address. This adds
		// no second resolution and does not change what address is dialed: the
		// policy-checked pinnedAddr below is unchanged from before.
		ctx = intercept.WithSandboxIdentity(ctx, host, pinnedIP)
		var conn net.Conn
		if baseDial != nil {
			conn, err = baseDial(ctx, network, pinnedAddr)
		} else {
			var d net.Dialer
			conn, err = d.DialContext(ctx, network, pinnedAddr)
		}
		if err != nil {
			decision := sandbox.EgressDecisionError
			if _, blocked := intercept.IsTargetBlocked(err); blocked {
				decision = "deny"
			} else if ctx.Err() != nil {
				decision = sandbox.EgressDecisionCancelled
			}
			policy.LogDecision(host, port, pinnedIP.String(), proto, decision, 0)
			return nil, err
		}
		return wrapAuditedPanelConn(conn, policy, host, port, pinnedIP.String(), proto), nil
	}
}

// FormatSandboxOutput joins a command's stdout and stderr the way tool results
// have always shown them and moves the worker's policy diagnostics to the front.
// actool.Capture keeps only the head of an oversized result, so a chatty command
// would otherwise hide the one line that says what the policy did.
//
// Only stderr is inspected, and only for the wrapper's own notices: a command
// that prints "[sandbox] ..." on stdout is ordinary output and keeps its order.
func FormatSandboxOutput(stdout, stderr string) string {
	diag, rest := splitPolicyDiagnostics(stderr)
	var b strings.Builder
	appendPart := func(part string) {
		if part == "" {
			return
		}
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteByte('\n')
		}
		b.WriteString(part)
	}
	appendPart(strings.Join(diag, "\n"))
	appendPart(stdout)
	appendPart(strings.Join(rest, "\n"))
	return b.String()
}

// splitPolicyDiagnostics separates the worker's policy lines from the rest of a
// stderr stream.
func splitPolicyDiagnostics(stderr string) (diag, rest []string) {
	if stderr == "" {
		return nil, nil
	}
	for _, line := range strings.Split(stderr, "\n") {
		if strings.Contains(line, landlock.DegradedNotice) || strings.Contains(line, landlock.RefusedNotice) || strings.HasPrefix(line, "[sandbox] ") {
			diag = append(diag, line)
			continue
		}
		rest = append(rest, line)
	}
	return diag, rest
}

var bashPreemptCancelGrace = 5 * time.Second

// withBashLoop runs a Bash or py_exec call as an active call of the recording
// proxy: command is the text the proxy reads, run gets the context and the
// environment that carry the call's own proxy token, and preempted is set when the
// proxy stopped the call. Without hooks run gets ctx and tc as they are and nil.
func withBashLoop(ctx context.Context, tc *actool.ToolContext, command string, run func(ctx context.Context, tc *actool.ToolContext, preempted *atomic.Bool) (actool.Result, error)) (actool.Result, error) {
	hooks, _ := bashLoopHooksFrom(ctx)
	if hooks.Begin == nil {
		return run(ctx, tc, nil)
	}
	taskID := bashLoopTaskID(ctx)
	if taskID == "" {
		return run(ctx, tc, nil)
	}

	subCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var preempted atomic.Bool
	var cancelOnce sync.Once
	onPreempt := func() {
		cancelOnce.Do(func() {
			preempted.Store(true)
			cancel()
		})
	}

	session := hooks.Begin(taskID, RunInfoFrom(ctx).IntentID, onPreempt)
	var finishOnce sync.Once
	finish := func() string {
		var digest string
		finishOnce.Do(func() {
			if session.Finish != nil {
				digest = session.Finish()
			}
		})
		return digest
	}
	defer finish()
	if session.Command != nil {
		session.Command(command)
	}

	callCtx := subCtx
	callTC := tc
	if tc != nil && session.ProxyURL != nil {
		tcCopy := *tc
		tcCopy.Env = rewriteBashProxyEnv(tc.Env, session.ProxyURL)
		callTC = &tcCopy
	}

	res, err := run(callCtx, callTC, &preempted)
	res = appendBashLoopDigest(res, finish())
	return res, err
}

// sandboxBashTool wraps the SDK Bash tool so Bash calls join the recording
// proxy's active-call tracker (per-call attribution and loop preemption).
type sandboxBashTool struct {
	actool.CoreTool
}

func (t *sandboxBashTool) Call(ctx context.Context, input json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	var in struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(input, &in)
	return withBashLoop(ctx, tc, in.Command, func(ctx context.Context, tc *actool.ToolContext, _ *atomic.Bool) (actool.Result, error) {
		return t.CoreTool.Call(ctx, input, tc)
	})
}

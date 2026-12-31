package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/artex/traffic"
)

type targetLivenessPinnedDial func(ctx context.Context, host string, port int) (net.Conn, netip.Addr, error)

const targetProbeDialTimeout = 3 * time.Second

var errTargetProbeBlocked = errors.New("target health probe blocked by target gate or block rule")

func probeTargetScheme(scheme string, port int) string {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "http":
		return "http"
	case "https":
		return "https"
	}
	switch port {
	case 443:
		return "https"
	case 80:
		return "http"
	}
	return ""
}

func probeTargetURL(scheme, host string, port int) string {
	if scheme == "" {
		scheme = probeTargetScheme("", port)
		if scheme == "" {
			scheme = "http"
		}
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/"
}

// targetProbeDialPinned opens connections to hostPort the way the task may
// reach it: target gate, block rules, sandbox egress policy and upstream proxy.
// It returns the concrete pinned IP selected and dialed for each connection so
// callers can recheck that exact destination immediately before writing
// request bytes. An error that wraps errTargetProbeBlocked means that nothing
// was sent.
func (s *Server) targetProbeDialPinned(ctx context.Context, taskID, hostPort, scheme string) (dial targetLivenessPinnedDial, outScheme string, ok bool) {
	if s == nil || s.m == nil || s.m.pg == nil {
		return nil, "", false
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, "", false
	}
	if _, err := strconv.ParseInt(taskID, 10, 64); err != nil {
		return nil, "", false
	}
	task, found := s.m.Task(taskID)
	if !found || task == nil {
		return nil, "", false
	}
	scope := task.targetScope(0)
	_, portStr, err := net.SplitHostPort(hostPort)
	if err != nil {
		return nil, "", false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return nil, "", false
	}
	// taskSandboxRunInfo attaches the RefreshScope/ResolveDeny callbacks, so
	// SandboxEgressPolicy reloads the current approved scope and block rules on
	// every Check instead of reusing a startup snapshot.
	info := taskSandboxRunInfo(s.m.pg, s.m.dir, taskID)
	pctx := agent.WithSandboxRunInfo(ctx, info)
	pol := agent.SandboxEgressPolicy(pctx)
	if pol == nil {
		return nil, "", false
	}
	var routeDial func(context.Context, string, string) (net.Conn, error)
	if proxy := strings.TrimSpace(s.m.GlobalProxy()); proxy != "" {
		open, err := traffic.ProxyDialer(proxyURLString(proxy))
		if err != nil {
			return nil, "", false
		}
		routeDial = open
	} else {
		d := &net.Dialer{Timeout: targetProbeDialTimeout, KeepAlive: 30 * time.Second}
		routeDial = d.DialContext
	}
	// PinnedDialerVia applies the task's Target Gate (and block rules) to the
	// dialed address and opens only addresses that decision compared. The
	// sandbox policy check runs first and records the pinned IP as the sandbox
	// identity, so a name that rebinds between the two lookups is rejected by
	// the gate instead of dialed.
	gateDial := intercept.PinnedDialerVia("target_health", true, routeDial)
	outScheme = probeTargetScheme(scheme, port)
	return func(dctx context.Context, h string, p int) (net.Conn, netip.Addr, error) {
		if !s.probeTargetGateAllowed(dctx, taskID, h, p, outScheme) {
			return nil, netip.Addr{}, errTargetProbeBlocked
		}
		pinned, err := pol.Check(dctx, h, p, "target_health")
		if err != nil {
			return nil, netip.Addr{}, fmt.Errorf("%w: %w", errTargetProbeBlocked, err)
		}
		blocked, err := s.probeTargetBlocked(dctx, taskID, h, p, pinned.String(), p, outScheme)
		if err != nil {
			return nil, netip.Addr{}, fmt.Errorf("%w: %w", errTargetProbeBlocked, err)
		}
		if blocked {
			return nil, netip.Addr{}, errTargetProbeBlocked
		}
		dctx = intercept.WithSandboxIdentity(dctx, h, pinned)
		dctx = intercept.WithTargetScope(dctx, scope)
		conn, err := gateDial(dctx, "tcp", net.JoinHostPort(pinned.String(), strconv.Itoa(p)))
		if err != nil {
			return nil, netip.Addr{}, err
		}
		return conn, pinned, nil
	}, outScheme, true
}

// probeTargetGateAllowed applies the task's Target Gate (when enabled) to the
// probe URL without creating an approval request or logging a new request: the
// target must already be covered by its rules, exemptions, grants or pin.
func (s *Server) probeTargetGateAllowed(ctx context.Context, taskID, host string, port int, scheme string) bool {
	return s.probeTargetGateAllowedPinned(ctx, taskID, host, port, scheme, "", netip.Addr{})
}

func (s *Server) probeTargetGateAllowedPinned(ctx context.Context, taskID, host string, port int, scheme, rawURL string, pinned netip.Addr) bool {
	if s == nil || s.m == nil || s.m.pg == nil {
		return false
	}
	tid, err := strconv.ParseInt(taskID, 10, 64)
	if err != nil || tid <= 0 {
		return false
	}
	t, ok := s.m.Task(taskID)
	if !ok || t == nil {
		return false
	}
	if !t.targetGate.Load() {
		return true
	}
	if s.m.interceptor == nil {
		return false
	}
	scope := t.targetScope(0)
	if rawURL == "" {
		rawURL = probeTargetURL(scheme, host, port)
	}
	if pinned.IsValid() {
		reqs, res := s.m.interceptor.CheckPinnedURL(intercept.WithTargetScope(ctx, scope), scope, "WebFetch", rawURL, host, port, pinned)
		return res.Code == "" && len(reqs) == 0
	}
	input, err := json.Marshal(map[string]string{"url": rawURL})
	if err != nil {
		return false
	}
	reqs, res := s.m.interceptor.CheckTargets(intercept.WithTargetScope(ctx, scope), scope, "WebFetch", input)
	return res.Code == "" && len(reqs) == 0
}

// probeTargetBlocked checks global and task block rules against the probe URL,
// hostname and pinned address. URL and fuzzy-IP rules are gate-only in the
// sandbox egress policy, so this closes that gap for the panel-originated HEAD.
func (s *Server) probeTargetBlocked(ctx context.Context, taskID, host string, port int, pinnedHost string, pinnedPort int, scheme string) (bool, error) {
	if s == nil || s.m == nil || s.m.pg == nil {
		return true, errors.New("no database")
	}
	tid, err := strconv.ParseInt(taskID, 10, 64)
	if err != nil || tid <= 0 {
		return true, errors.New("invalid task id")
	}
	rules, err := s.m.pg.ListAssetInterceptRules()
	if err != nil {
		return true, err
	}
	block, _, err := s.m.pg.Assets().TaskInterceptRulesSplit(tid)
	if err != nil {
		return true, err
	}
	rules = append(rules, block...)
	if pinnedPort <= 0 || pinnedPort > 65535 {
		return true, errors.New("invalid pinned port")
	}
	return probeTargetRuleBlocked(rules, host, port, pinnedHost, scheme), nil
}

func probeTargetRuleBlocked(rules []db.AssetInterceptRule, host string, port int, pinnedHost, scheme string) bool {
	domains := []string{}
	ips := []string{}
	if h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), "."); h != "" {
		if net.ParseIP(h) != nil {
			ips = append(ips, h)
		} else {
			domains = append(domains, h)
		}
	}
	if p := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(pinnedHost)), "."); p != "" {
		if net.ParseIP(p) != nil {
			ips = append(ips, p)
		} else {
			domains = append(domains, p)
		}
	}
	urls := []string{}
	if scheme == "" {
		urls = []string{probeTargetURL("http", host, port), probeTargetURL("https", host, port)}
	} else {
		urls = []string{probeTargetURL(scheme, host, port)}
	}
	_, _, hit := db.MatchAssetInterceptRules(rules, domains, ips, urls)
	return hit
}

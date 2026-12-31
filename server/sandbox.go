package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/sandbox"
)

// sandboxReadiness reports whether a task may start. The local execution path
// needs no runner; only a heavy worker memory profile is unavailable without
// one.
type sandboxReadiness struct {
	required bool
}

func (r sandboxReadiness) check(profile string) error {
	if profile != db.WorkerMemoryProfileHeavy {
		return nil
	}
	return fmt.Errorf("worker_memory_profile=heavy requires the sandbox runner, which this deployment does not include")
}

func (s *Server) checkSandboxReady(ctx context.Context) error {
	return nil
}

func (s *Server) checkSandboxWorkerMemoryProfile(ctx context.Context, profile string) error {
	return sandboxReadiness{}.check(profile)
}

// workerMemoryProfilesResponse reports what the deployment accepts so the
// new-task form only offers an enabled heavy profile.
type workerMemoryProfilesResponse struct {
	StandardMiB         int64 `json:"standard_mib,omitempty"`
	HeavyMiB            int64 `json:"heavy_mib,omitempty"`
	HeavyAvailable      bool  `json:"heavy_available"`
	SandboxModeRequired bool  `json:"sandbox_required"`
}

func (s *Server) getWorkerMemoryProfiles(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, workerMemoryProfilesResponse{})
}

// taskSandboxRunInfo builds the per-task egress metadata (including scope
// domains and CIDRs) from PostgreSQL.
func taskSandboxRunInfo(pg *db.DB, dataDir, taskID string) agent.SandboxRunInfo {
	// A policy error clears the initial grants. Refreshes also return the
	// error so callers can distinguish an unavailable policy from an empty one.
	info, _ := taskSandboxRunInfoChecked(pg, dataDir, taskID)
	info.RefreshScope = func(ctx context.Context) ([]string, []string, error) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		fresh, err := taskSandboxRunInfoCheckedContext(ctx, pg, dataDir, taskID)
		if err != nil {
			return nil, nil, err
		}
		return fresh.ScopeDomains, fresh.ScopeCIDRs, nil
	}
	info.PinPathGrants = func(ctx context.Context) ([]sandbox.PathGrant, func(), error) {
		tid, err := strconv.ParseInt(taskID, 10, 64)
		if pg == nil || err != nil || tid <= 0 {
			return nil, nil, errors.New("missing task path policy")
		}
		return pg.PinTaskPathGrants(ctx, tid)
	}
	info.ResolveDeny = func(ctx context.Context) ([]sandbox.DenyRule, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fresh, err := taskSandboxRunInfoCheckedContext(ctx, pg, dataDir, taskID)
		if err != nil {
			return nil, err
		}
		return fresh.DenyRules, nil
	}
	info.NetworkAccessRules = func(ctx context.Context) ([]db.AssetInterceptRule, error) {
		if pg == nil {
			return nil, errors.New("no database")
		}
		tid, err := strconv.ParseInt(taskID, 10, 64)
		if err != nil || tid <= 0 {
			return nil, fmt.Errorf("invalid task id %q", taskID)
		}
		var enabled bool
		if err := pg.QueryRowContext(ctx, `SELECT target_gate FROM tasks WHERE id=$1`, tid).Scan(&enabled); err != nil {
			return nil, err
		}
		// Declarations must not ask an operator to approve an explicitly blocked
		// destination even when runtime target-gate enforcement is disabled.
		rules, err := pg.ListAssetInterceptRulesContext(ctx)
		if err != nil {
			return nil, err
		}
		block, _, err := pg.Assets().TaskInterceptRulesSplitContext(ctx, tid)
		if err != nil {
			return nil, err
		}
		return append(rules, block...), nil
	}
	return info
}

// taskSandboxRunInfoChecked is taskSandboxRunInfo plus the read errors it met.
// The returned scope is the same either way; callers that require a complete
// read (for example before persisting a policy) can refuse a partial result.
func taskSandboxRunInfoChecked(pg *db.DB, dataDir, taskID string) (agent.SandboxRunInfo, error) {
	return taskSandboxRunInfoCheckedContext(context.Background(), pg, dataDir, taskID)
}

func taskSandboxRunInfoCheckedContext(ctx context.Context, pg *db.DB, dataDir, taskID string) (agent.SandboxRunInfo, error) {
	info := agent.SandboxRunInfo{
		TaskID:  taskID,
		TaskDir: filepath.Join(dataDir, "tasks", taskID),
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return info, err
	}
	if pg == nil {
		return info, errors.New("no database")
	}
	tid, err := strconv.ParseInt(taskID, 10, 64)
	if err != nil || tid <= 0 {
		return info, fmt.Errorf("invalid task id %q", taskID)
	}
	var errs []error
	seenDom := map[string]bool{}
	seenCIDR := map[string]bool{}
	addDom := func(d string, port int) {
		d = strings.ToLower(strings.TrimSpace(d))
		d = strings.TrimPrefix(d, "*.")
		d = strings.TrimPrefix(d, ".")
		// The "=" marker is produced only for an exact_host row. A suffix
		// value that starts with it is dropped, so it cannot be read as an
		// exact grant. A suffix that merely contains "=" stays here: the
		// overlay still rejects it when it is not a hostname.
		if d == "" || strings.HasPrefix(d, "=") {
			return
		}
		wire := db.FormatScopeDomainWire(d, false, port)
		if !seenDom[wire] {
			seenDom[wire] = true
			info.ScopeDomains = append(info.ScopeDomains, wire)
		}
	}
	addCIDR := func(c string, port int) {
		wire := db.FormatScopeCIDRWire(c, port)
		if wire != "" && !seenCIDR[wire] {
			seenCIDR[wire] = true
			info.ScopeCIDRs = append(info.ScopeCIDRs, wire)
		}
	}
	// addExact records one hostname. The leading "=" tells the egress policy
	// to match that name only. A value that is not a single host is dropped,
	// so a target approval cannot widen into a suffix.
	addExact := func(d string, port int) {
		d = strings.ToLower(strings.TrimSpace(d))
		d = strings.TrimSuffix(d, ".")
		if d == "" || strings.ContainsAny(d, "*= \t") || strings.HasPrefix(d, ".") || strings.Contains(d, "..") {
			return
		}
		marked := db.FormatScopeDomainWire(d, true, port)
		if !seenDom[marked] {
			seenDom[marked] = true
			info.ScopeDomains = append(info.ScopeDomains, marked)
		}
	}
	seenDeny := map[string]bool{}
	ignoredDenyKinds := 0
	addDeny := func(r db.AssetInterceptRule) {
		if !r.Enabled {
			return
		}
		// A stored rule may be older than the checks of the write path.
		req := assetInterceptRuleReq{Kind: r.Kind, Pattern: r.Pattern}
		if err := validateStoredBlockRule(&req); err != nil {
			errs = append(errs, fmt.Errorf("deny rule %d: %w", r.ID, err))
			return
		}
		switch req.Kind {
		case "exact_url", "fuzzy_url", "fuzzy_ip":
			// URL and fuzzy-IP rules remain enforced by the target gate; they have
			// no safe L3/L4 representation for a raw socket policy.
			ignoredDenyKinds++
			return
		}
		key := req.Kind + "\x00" + req.Pattern
		if seenDeny[key] {
			return
		}
		seenDeny[key] = true
		info.DenyRules = append(info.DenyRules, sandbox.DenyRule{Kind: req.Kind, Pattern: req.Pattern})
	}
	if rows, err := pg.QueryContext(ctx, `SELECT kind, COALESCE(domain,''), COALESCE(net::text,''), COALESCE(value,''), COALESCE(port,0) FROM task_scope WHERE task_id=$1 AND approved_by_operator=true AND COALESCE(expanded,false)=false`, tid); err == nil {
		defer rows.Close()
		for rows.Next() {
			var kind, dom, netStr, val string
			var port int
			if err := rows.Scan(&kind, &dom, &netStr, &val, &port); err != nil {
				errs = append(errs, fmt.Errorf("task_scope: %w", err))
			} else {
				switch kind {
				case "domain", "root_domain", "subdomain":
					if dom != "" {
						addDom(dom, port)
					} else {
						addDom(val, port)
					}
				case "exact_host":
					if dom != "" {
						addExact(dom, port)
					} else {
						addExact(val, port)
					}
				case "cidr", "ip", "ip_range":
					if netStr != "" {
						addCIDR(netStr, port)
					} else {
						addCIDR(val, port)
					}
				}
			}
		}
		if err := rows.Err(); err != nil {
			errs = append(errs, fmt.Errorf("task_scope: %w", err))
		}
	} else {
		errs = append(errs, fmt.Errorf("task_scope: %w", err))
	}
	if err := ctx.Err(); err != nil {
		errs = append(errs, err)
		info.ScopeDomains = nil
		info.ScopeCIDRs = nil
		return info, errors.Join(errs...)
	}
	// Read both actions in one query so a concurrent edit cannot split the
	// task's allow and block decisions across two different snapshots.
	if block, allow, err := pg.Assets().TaskInterceptRulesSplitContext(ctx, tid); err == nil {
		for _, r := range allow {
			if !r.Enabled {
				continue
			}
			switch r.Kind {
			case "exact_domain", "domain_suffix":
				addDom(r.Pattern, 0)
			case "cidr", "exact_ip":
				addCIDR(r.Pattern, 0)
			}
		}
		for _, r := range block {
			addDeny(r)
		}
	} else {
		errs = append(errs, fmt.Errorf("task_intercept_rules: %w", err))
	}
	if err := ctx.Err(); err != nil {
		errs = append(errs, err)
		info.ScopeDomains = nil
		info.ScopeCIDRs = nil
		return info, errors.Join(errs...)
	}
	// Global asset rules are blocks by definition. Task-level block rules must
	// reach the same egress policy as the target gate; otherwise panel dials
	// can bypass an operator's deny rule (#802).
	if rules, err := pg.ListAssetInterceptRulesContext(ctx); err == nil {
		for _, r := range rules {
			addDeny(r)
		}
	} else {
		log.Printf("[egress] task %s: read global block rules: %v", taskID, err)
		errs = append(errs, fmt.Errorf("asset_intercept_rules: %w", err))
	}
	if len(errs) != 0 {
		// The initial caller can use this value without consulting the error.
		// Never expose partial grants if reading or validating the policy failed.
		info.ScopeDomains = nil
		info.ScopeCIDRs = nil
	}
	if ignoredDenyKinds > 0 {
		log.Printf("[egress] task %s: %d block rule(s) have no network-layer equivalent; target gate still enforces them", taskID, ignoredDenyKinds)
	}
	sort.Slice(info.DenyRules, func(i, j int) bool {
		if info.DenyRules[i].Kind != info.DenyRules[j].Kind {
			return info.DenyRules[i].Kind < info.DenyRules[j].Kind
		}
		return info.DenyRules[i].Pattern < info.DenyRules[j].Pattern
	})
	return info, errors.Join(errs...)
}

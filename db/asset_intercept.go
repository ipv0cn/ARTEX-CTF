package db

import (
	"context"
	"time"
)

// AssetInterceptRule is one asset-level rule row. The asset-interception
// feature (the global asset_intercept_rules blocklist, its CRUD, its API and its
// operator page) has been removed from this fork, and nothing reads
// asset_intercept_rules any more — see ListAssetInterceptRulesContext.
//
// The type stays because it is the shared row shape of the layer underneath:
// task-level rules (task_intercept_rules, action=block|allow), the target-gate
// block rules, the asset gate in EvaluateAssetGate and the Turbo auto-approval
// guard all match through it. Removing the type would remove the substrate of
// task-level interception, which is deliberately kept.
type AssetInterceptRule struct {
	ID      int64  `json:"id"`
	Enabled bool   `json:"enabled"`
	Kind    string `json:"kind"` // exact_domain|exact_ip|exact_url|domain_suffix|fuzzy_domain|fuzzy_ip|fuzzy_url|cidr
	Pattern string `json:"pattern"`
	Note    string `json:"note"`
	Builtin bool   `json:"builtin"`
	// Action is only used by task-level rules: 'block'=intercept, 'allow'=allow (whitelist).
	// Global rules had no such column and were always treated as intercept.
	Action    string    `json:"action,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ListAssetInterceptRules returns the global asset blocklist. The feature was
// removed, so it always returns no rules and never touches the database: callers
// that still combine "global ∪ task-level" rules now get only the task-level
// ones. The table itself is left in place (no drop, no migration rewrite).
func (d *DB) ListAssetInterceptRules() ([]AssetInterceptRule, error) {
	return nil, nil
}

// ListAssetInterceptRulesContext is ListAssetInterceptRules under a context.
func (d *DB) ListAssetInterceptRulesContext(_ context.Context) ([]AssetInterceptRule, error) {
	return nil, nil
}

package db

import (
	"context"
	"database/sql"
	"strings"
)

// egressExecer is satisfied by *DB, *sql.DB and *sql.Tx.
type egressExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// ScopeEgress is one materialized egress entry an operator approval granted.
// Port == 0 permits all ports; Port in 1..65535 restricts the grant to that exact port.
type ScopeEgress struct {
	Kind  string `json:"kind"` // domain|exact_host|cidr
	Value string `json:"value"`
	Port  int    `json:"port,omitempty"`
}

// TaskEgressGrants returns the normalized egress entries an operator approved
// for this task: the task's approved, unexpanded task_scope rows. Unapproved
// rows (agent-written, expanded) grant nothing, and task allow
// interception rules play no role here either: they satisfy neither the
// network nor the gate (TestAllowRuleDoesNotSatisfyGate). The target gate
// consults this set so it cannot demand an approval for a target whose
// address space the operator already granted.
func (d *DB) TaskEgressGrants(taskID int64) ([]ScopeEgress, error) {
	return d.TaskEgressGrantsContext(context.Background(), taskID)
}

// TaskEgressGrantsContext is TaskEgressGrants honoring ctx cancellation and
// deadlines.
func (d *DB) TaskEgressGrantsContext(ctx context.Context, taskID int64) ([]ScopeEgress, error) {
	if taskID <= 0 {
		return nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	type grantKey struct {
		value string
		port  int
	}
	seenDom := map[grantKey]bool{}
	seenExact := map[grantKey]bool{}
	seenCIDR := map[grantKey]bool{}
	var out []ScopeEgress
	add := func(kind, value string, port int) {
		if port < 0 || port > 65535 {
			return
		}
		if kind == "domain" || kind == "exact_host" {
			value = strings.ToLower(strings.TrimSpace(value))
			value = strings.TrimPrefix(value, "*.")
			value = strings.TrimPrefix(value, ".")
			value = strings.TrimSuffix(value, ".")
		} else {
			value = strings.TrimSpace(value)
		}
		if value == "" {
			return
		}
		seen := seenCIDR
		switch kind {
		case "domain":
			seen = seenDom
		case "exact_host":
			seen = seenExact
		}
		k := grantKey{value: value, port: port}
		if !seen[k] {
			seen[k] = true
			out = append(out, ScopeEgress{Kind: kind, Value: value, Port: port})
		}
	}
	rows, err := d.QueryContext(ctx, `SELECT kind, COALESCE(domain,''), COALESCE(net::text,''), COALESCE(value,''), COALESCE(port,0) FROM task_scope WHERE task_id=$1 AND approved_by_operator=true AND COALESCE(expanded,false)=false`, taskID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var kind, dom, netStr, val string
		var port int
		if rows.Scan(&kind, &dom, &netStr, &val, &port) != nil {
			continue
		}
		switch kind {
		case "domain", "root_domain", "subdomain":
			if dom != "" {
				add("domain", dom, port)
			} else {
				add("domain", val, port)
			}
		case "exact_host":
			if dom != "" {
				add("exact_host", dom, port)
			} else {
				add("exact_host", val, port)
			}
		case "cidr", "ip", "ip_range":
			if netStr != "" {
				add("cidr", netStr, port)
			} else {
				add("cidr", val, port)
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	return out, nil
}

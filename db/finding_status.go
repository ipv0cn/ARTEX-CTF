package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// This file carries the finding-status side-effect layer: single, batch and
// in-transaction status updates with their node mirror and goal-reopening
// logic, plus the goal-invalidation status list. It was ported out of the
// removed IM notification module; the status semantics are unchanged.

// UpdateFindingStatus applies a finding's disposition status in one
// transaction, together with the node mirror and status side effects (goal
// reopening, lessons).
//
// Returns from=the status before the change; found=whether the finding exists.
//
// Two deliberate behaviors:
//   - When the finding does not exist, return found=false with no writes at all; the
//     caller translates that into a 404.
//   - Resubmitting the same value, or an automation script replaying idempotently,
//     is a no-op beyond the found=true answer.
func (d *DB) UpdateFindingStatus(ctx context.Context, id int64, status string) (from string, found bool, err error) {
	return d.PatchFinding(ctx, id, FindingPatch{Status: &status})
}

// FindingStatusBatchResult is one id's outcome in a bulk status update.
type FindingStatusBatchResult struct {
	ID      int64  `json:"id"`
	From    string `json:"from,omitempty"`
	Found   bool   `json:"found"`
	Changed bool   `json:"changed"`
}

// UpdateFindingStatuses updates several findings to the same status in one
// transaction. It returns a result per id, so an unknown id is reported as
// found=false instead of hiding the others; a database error rolls the whole
// batch back. Per-id semantics are identical to the single-row path: a no-op
// reports changed=false.
func (d *DB) UpdateFindingStatuses(ctx context.Context, ids []int64, status string) ([]FindingStatusBatchResult, error) {
	return d.updateFindingStatuses(ctx, ids, status, nil)
}

// UpdateFindingStatusesForTasks is the task-bound tool path. Every
// existing finding in the batch must be owned by one of taskIDs; the ownership
// checks and updates share one transaction, so a foreign id rolls back the
// whole request. Missing ids retain the ordinary found=false batch result.
func (d *DB) UpdateFindingStatusesForTasks(ctx context.Context, ids []int64, status string, taskIDs []int64) ([]FindingStatusBatchResult, error) {
	if len(taskIDs) == 0 {
		return nil, errors.New("at least one task scope is required")
	}
	return d.updateFindingStatuses(ctx, ids, status, taskIDs)
}

func (d *DB) updateFindingStatuses(ctx context.Context, ids []int64, status string, taskIDs []int64) ([]FindingStatusBatchResult, error) {
	out := make([]FindingStatusBatchResult, 0, len(ids))
	err := d.WithEvidenceTx(ctx, func(tx *sql.Tx) error {
		changedIDs := make([]int64, 0, len(ids))
		for _, id := range ids {
			if len(taskIDs) > 0 {
				var owner sql.NullInt64
				err := tx.QueryRowContext(ctx, `SELECT task_id FROM findings WHERE id=$1 FOR UPDATE`, id).Scan(&owner)
				if errors.Is(err, sql.ErrNoRows) {
					out = append(out, FindingStatusBatchResult{ID: id})
					continue
				}
				if err != nil {
					return err
				}
				if !owner.Valid || !slices.Contains(taskIDs, owner.Int64) {
					return fmt.Errorf("finding %d belongs to another task", id)
				}
			}
			from, found, changed, err := setFindingStatusTx(ctx, tx, id, status, d.decoyTrafficChecker())
			if err != nil {
				return err
			}
			if changed {
				changedIDs = append(changedIDs, id)
			}
			out = append(out, FindingStatusBatchResult{ID: id, From: from, Found: found, Changed: changed})
		}
		return syncLessonsForFindingsTx(ctx, tx, changedIDs)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GoalInvalidatingFindingStatuses is the single source of truth for finding
// triage statuses that mean "not a valid vulnerability" and therefore cannot
// prove or keep a goal met (#269). Both db goal-reopen logic and agent
// prove_goal checks use this list so they cannot drift.
//
// FindingRiskAccepted is deliberately excluded: it represents a real finding
// whose risk is accepted, not an invalid one, so it may prove a goal and must
// never reopen one.
var GoalInvalidatingFindingStatuses = []string{
	FindingFalsePositive,
	FindingDuplicate,
	FindingIgnored,
}

// FindingStatusInvalidatesGoal reports whether a finding disposition means the
// finding is not a valid vulnerability and therefore cannot prove or keep a
// goal met.
func FindingStatusInvalidatesGoal(status string) bool {
	s := strings.ToLower(strings.TrimSpace(status))
	return slices.Contains(GoalInvalidatingFindingStatuses, s)
}

// reopenGoalsProvedByNodeTx resets any goal node proved by nodeID back to
// open inside the caller's transaction, unless an eligible proof still
// holds that goal. Candidates include goals closed through a capability:
// prove_goal records only the capability's proves edge, and the validated
// finding sits in the capability's proving_ids, so withdrawal of that
// finding must resolve through the capability to reach the goal.
//
// Eligibility mirrors prove_goal's fresh verification as closely as stored
// state allows. A finding counts only when its status is not in
// GoalInvalidatingFindingStatuses AND it still carries a proof-bearing
// binding (baseline is the normal control exchange and never proves) whose
// snapshot host matches one of the finding's linked assets (domain, IP,
// bound domains, service URL host, or a root_domain asset covering the
// host). A role-only check would let a historical edge hold a goal met on
// a baseline host-matching exchange plus proof traffic for another host,
// which fresh verification refuses. A fact counts only under the same
// provenance bar prove_goal applies: observed, with source and provenance
// paired (tool_output with recorded_activity, operator_input with
// operator_input), tied to a matching recorded activity of the same task,
// and with its evidence text verified against that activity (every quoted
// line in the tool result, or the summary contained in the operator
// quote). Quoted lines are trimmed and operator text is collapsed with
// the same Unicode whitespace set Go's strings.TrimSpace and
// strings.Fields use (spelled out explicitly, never the locale-dependent
// PostgreSQL whitespace class), so the fallback and fresh verification
// normalize identically. Stored labels alone never keep a goal met, so a fact the Agent
// never accepted as proof cannot substitute for a withdrawn finding.
// Capability facts count only when held and verified with at least one
// eligible proving finding or fact, never on their own observed
// confidence. Candidates are scoped to the goal's own exploration: a
// capability can record inherited (other-task) proving ids, but Agent
// proof requires a task-local proving node, so an inherited id never
// qualified here and withdrawing it must not reopen this goal; a local
// legacy proof in the same capability still reconciles. A bound traffic
// snapshot is the copied evidence record and stays authoritative for
// keeping a goal met after capture retention or deletion removes its
// source exchange (that preservation is deliberate); fresh prove_goal
// additionally requires the live exchange so unbound references cannot
// enter as proof. The withdrawn
// node itself is rechecked the same way, so a finding that still has a
// second host-matching proof keeps its goal met. All proves edges are
// preserved for history; only the goal state changes.
func reopenGoalsProvedByNodeTx(ctx context.Context, tx *sql.Tx, nodeID int64, decoyChecker DecoyTrafficChecker) error {
	// Lock the candidate goals in ascending id order first, the same order
	// CompleteTaskIfGoalsSettled locks goal rows, so a finding proving two
	// goals cannot deadlock completion against this reopen.
	rows, err := tx.QueryContext(ctx, `
		SELECT g.id
		FROM exploration_nodes g
		WHERE g.id IN (
			SELECT DISTINCT gg.id
			FROM exploration_nodes gg
			JOIN exploration_edges e ON e.dst_id = gg.id AND e.rel = $2
			JOIN exploration_nodes src ON src.id = e.src_id
			WHERE gg.kind = $3
			  AND gg.state = 'met'
			  AND src.exploration_id = gg.exploration_id
			  AND EXISTS (SELECT 1 FROM exploration_nodes withdrawn
			              WHERE withdrawn.id = $1
			                AND withdrawn.exploration_id = gg.exploration_id)
			  AND (src.id = $1
			    OR (src.kind = $4
			        AND src.payload->>'subtype' = $5
			        AND jsonb_typeof(src.payload->'proving_ids') = 'array'
			        AND src.payload->'proving_ids' @> to_jsonb($1))))
		ORDER BY g.id
		FOR UPDATE`, nodeID, RelProves, KindGoal, KindFact, FactSubtypeCapability)
	if err != nil {
		return err
	}
	var candidateIDs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		candidateIDs = append(candidateIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(candidateIDs) == 0 {
		return nil
	}
	decoyOnlyNodeIDs, err := findDecoyOnlyFindingNodesTx(ctx, tx, candidateIDs, decoyChecker)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		WITH candidates AS (
			SELECT id, exploration_id
			FROM exploration_nodes
			WHERE id = ANY($1::bigint[])
			  AND kind = $3
			  AND state = 'met'
		),
		proof_srcs AS (
			SELECT pe.dst_id AS goal_id, c.exploration_id, src.id, src.kind, src.payload
			FROM exploration_edges pe
			JOIN candidates c ON c.id = pe.dst_id
			JOIN exploration_nodes src ON src.id = pe.src_id
				AND src.exploration_id = c.exploration_id
			WHERE pe.rel = $2
		),
		universe AS (
			SELECT goal_id, exploration_id, id, kind, payload, true AS direct FROM proof_srcs
			UNION
			SELECT cap.goal_id, cap.exploration_id, pn.id, pn.kind, pn.payload, false
			FROM proof_srcs cap
			JOIN exploration_nodes pn ON pn.id IN (
				SELECT elem::bigint
				FROM jsonb_array_elements_text(cap.payload->'proving_ids') elem
				WHERE elem ~ '^[0-9]+$')
				AND pn.exploration_id = cap.exploration_id
			WHERE cap.kind = $5
			  AND cap.payload->>'subtype' = $7
			  AND jsonb_typeof(cap.payload->'proving_ids') = 'array'
		),
		eligible_base AS (
			SELECT u.goal_id, u.id
			FROM universe u
			WHERE (u.kind = $4
				AND NOT (u.id = ANY(COALESCE($8::bigint[], '{}'::bigint[])))
				AND EXISTS (
					SELECT 1
					FROM findings f
					JOIN finding_traffic_bindings b ON b.finding_id = f.id
					JOIN traffic_evidence_snapshots s ON s.id = b.snapshot_id
					CROSS JOIN LATERAL (SELECT LOWER(BTRIM(REGEXP_REPLACE(
						SPLIT_PART(SPLIT_PART(SPLIT_PART(REGEXP_REPLACE(COALESCE(s.url, ''),
							'^[A-Za-z][A-Za-z0-9+.-]*://', ''), '/', 1), '?', 1), '#', 1),
						'^.*@', ''))) AS hostport) hp
					CROSS JOIN LATERAL (SELECT RTRIM(CASE WHEN LEFT(hp.hostport, 1) = '['
						THEN SPLIT_PART(SUBSTRING(hp.hostport FROM 2), ']', 1)
						ELSE SPLIT_PART(hp.hostport, ':', 1) END, '.') AS snap_host) sh
					WHERE f.node_id = u.id
					  AND NOT (LOWER(BTRIM(COALESCE(f.status, ''))) = ANY($6::text[]))
					  AND (LOWER(BTRIM(b.role)) IN ('proof', 'verification')
					       OR (LOWER(BTRIM(b.role)) = 'supporting'
					           AND NOT EXISTS (
					               SELECT 1 FROM finding_traffic_bindings b2
					               WHERE b2.finding_id = f.id
					                 AND LOWER(BTRIM(b2.role)) IN ('proof', 'verification')
					           )))
					  AND BTRIM(COALESCE(s.source_traffic_id, '')) <> ''
					  AND sh.snap_host <> ''
					  AND EXISTS (
						SELECT 1
						FROM assets a
						CROSS JOIN LATERAL (SELECT LOWER(BTRIM(REGEXP_REPLACE(
							SPLIT_PART(SPLIT_PART(SPLIT_PART(REGEXP_REPLACE(COALESCE(a.url, ''),
								'^[A-Za-z][A-Za-z0-9+.-]*://', ''), '/', 1), '?', 1), '#', 1),
							'^.*@', ''))) AS hostport) ahp
						CROSS JOIN LATERAL (SELECT RTRIM(CASE WHEN LEFT(ahp.hostport, 1) = '['
							THEN SPLIT_PART(SUBSTRING(ahp.hostport FROM 2), ']', 1)
							ELSE SPLIT_PART(ahp.hostport, ':', 1) END, '.') AS asset_host) ah
						WHERE a.id IN (
							SELECT elem::bigint
							FROM jsonb_array_elements_text(
								CASE WHEN jsonb_typeof(f.asset_ids) = 'array'
								     THEN f.asset_ids ELSE '[]'::jsonb END) elem
							WHERE elem ~ '^[0-9]+$')
						  AND (sh.snap_host = LOWER(RTRIM(BTRIM(COALESCE(a.domain, '')), '.'))
						    OR sh.snap_host = LOWER(RTRIM(BTRIM(COALESCE(a.ip, '')), '.'))
						    OR sh.snap_host = ANY (SELECT LOWER(RTRIM(BTRIM(bd), '.'))
						                            FROM unnest(COALESCE(a.bound_domains, '{}'::text[])) bd)
						    OR sh.snap_host = ah.asset_host
						    OR (a.type = 'root_domain'
						        AND LOWER(RTRIM(BTRIM(COALESCE(a.domain, '')), '.')) <> ''
						        AND RIGHT(sh.snap_host,
						              LENGTH(LOWER(RTRIM(BTRIM(COALESCE(a.domain, '')), '.'))) + 1)
						            = '.' || LOWER(RTRIM(BTRIM(COALESCE(a.domain, '')), '.'))))
					  )
				))
			   OR (u.kind = $5
			       AND COALESCE(u.payload->>'subtype', '') <> $7
			       AND LOWER(BTRIM(COALESCE(u.payload->>'confidence', ''))) = 'observed'
			       AND EXISTS (
					SELECT 1
					FROM activity act
					WHERE act.exploration_id = u.exploration_id
					  AND COALESCE(u.payload->>'provenance_activity_id', '') ~ '^[0-9]{1,18}$'
					  AND act.id = (u.payload->>'provenance_activity_id')::bigint
					  AND (
						(LOWER(BTRIM(COALESCE(u.payload->>'source', ''))) = 'tool_output'
						 AND LOWER(BTRIM(COALESCE(u.payload->>'provenance', ''))) = 'recorded_activity'
						 AND jsonb_typeof(u.payload->'evidence') = 'string'
						 AND act.kind = 'tool_result'
						 AND COALESCE(act.worker, '') <> 'dnslog'
						 AND COALESCE(act.metadata->>'source', '') <> 'target_response'
						 AND COALESCE(act.metadata->>'oob_callback', '') <> 'true'
						 AND COALESCE(act.metadata->>'kind', '') NOT IN ('oob_callback', 'dnslog_oob_callback')
						 AND NOT (COALESCE(act.tool, '') = 'dnslog'
							AND (COALESCE(act.summary, '') LIKE 'OOB DNSLog callback %'
							     OR strpos(COALESCE(act.detail, ''), 'dnslog_oob ') > 0
							     OR strpos(COALESCE(act.detail, ''), 'dnslog_oob_callback') > 0))
						 AND EXISTS (
							SELECT 1
							FROM (SELECT DISTINCT BTRIM(line, E' \t\r\f\x0b\u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000') AS line
							      FROM unnest(string_to_array(COALESCE(u.payload->>'evidence', ''), E'\n')) AS line) lines
							WHERE lines.line <> ''
							HAVING COUNT(*) BETWEEN 1 AND 20
							   AND (bool_and((char_length(lines.line) >= 12
							                  AND strpos(COALESCE(act.detail, ''), lines.line) > 0)
							                 OR (char_length(lines.line) < 12
							                     AND lines.line IN (SELECT BTRIM(dl, E' \t\r\f\x0b\u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000')
							                                        FROM unnest(string_to_array(COALESCE(act.detail, ''), E'\n')) AS dl)))
							        OR bool_and((char_length(lines.line) >= 12
							                     AND strpos(COALESCE(act.summary, ''), lines.line) > 0)
							                    OR (char_length(lines.line) < 12
							                        AND lines.line IN (SELECT BTRIM(sl, E' \t\r\f\x0b\u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000')
							                                           FROM unnest(string_to_array(COALESCE(act.summary, ''), E'\n')) AS sl))))))
						OR
						(LOWER(BTRIM(COALESCE(u.payload->>'source', ''))) = 'operator_input'
						 AND LOWER(BTRIM(COALESCE(u.payload->>'provenance', ''))) = 'operator_input'
						 AND jsonb_typeof(u.payload->'summary') = 'string'
						 AND jsonb_typeof(u.payload->'evidence') = 'string'
						 AND act.worker = 'user'
						 AND act.kind = 'user'
						 AND BTRIM(REGEXP_REPLACE(LOWER(COALESCE(u.payload->>'summary', '')), E'[ \t\n\r\f\x0b\u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+', ' ', 'g')) <> ''
						 AND strpos(BTRIM(REGEXP_REPLACE(LOWER(COALESCE(u.payload->>'evidence', '')), E'[ \t\n\r\f\x0b\u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+', ' ', 'g')),
						            BTRIM(REGEXP_REPLACE(LOWER(COALESCE(u.payload->>'summary', '')), E'[ \t\n\r\f\x0b\u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+', ' ', 'g'))) > 0)
					  )
			       ))
		),
		eligible AS (
			SELECT goal_id, id FROM eligible_base
			UNION
			SELECT u.goal_id, u.id
			FROM universe u
			WHERE u.direct
			  AND u.kind = $5
			  AND u.payload->>'subtype' = $7
			  AND COALESCE(u.payload->>'status', '') IN ('', 'held')
			  AND u.payload->'verified' = 'true'::jsonb
			  AND jsonb_typeof(u.payload->'proving_ids') = 'array'
			  AND EXISTS (
				SELECT 1
				FROM jsonb_array_elements_text(u.payload->'proving_ids') elem
				JOIN eligible_base eb ON eb.goal_id = u.goal_id AND eb.id = elem::bigint
				WHERE elem ~ '^[0-9]+$')
		)
		UPDATE exploration_nodes g
		SET state = 'open',
		    blocked_reason = NULL,
		    content_version = content_version + 1
		WHERE g.id IN (SELECT id FROM candidates)
		  AND g.state = 'met'
		  AND NOT EXISTS (
			SELECT 1
			FROM proof_srcs ps
			JOIN eligible e ON e.goal_id = ps.goal_id AND e.id = ps.id
			WHERE ps.goal_id = g.id
		  )`,
		candidateIDs, RelProves, KindGoal, KindFinding, KindFact, GoalInvalidatingFindingStatuses, FactSubtypeCapability, decoyOnlyNodeIDs)
	return err
}

// findDecoyOnlyFindingNodesTx inspects every candidate finding that would
// otherwise keep one of candidateIDs met under effective proof selection and
// returns those whose selected proof exchanges are all suspected decoys.
// Retention-pruned snapshots (ErrTrafficExchangeNotFound) stay authoritative
// per reopenGoalsProvedByNodeTx's contract; other checker errors fail closed.
func findDecoyOnlyFindingNodesTx(ctx context.Context, tx *sql.Tx, candidateIDs []int64, decoyChecker DecoyTrafficChecker) ([]int64, error) {
	excluded := []int64{}
	if decoyChecker == nil || len(candidateIDs) == 0 {
		return excluded, nil
	}
	rows, err := tx.QueryContext(ctx, `
		WITH candidates AS (
			SELECT id, exploration_id
			FROM exploration_nodes
			WHERE id = ANY($1::bigint[])
			  AND kind = $3
			  AND state = 'met'
		),
		proof_srcs AS (
			SELECT pe.dst_id AS goal_id, c.exploration_id, src.id, src.kind, src.payload
			FROM exploration_edges pe
			JOIN candidates c ON c.id = pe.dst_id
			JOIN exploration_nodes src ON src.id = pe.src_id
				AND src.exploration_id = c.exploration_id
			WHERE pe.rel = $2
		),
		universe AS (
			SELECT goal_id, exploration_id, id, kind, payload FROM proof_srcs
			UNION
			SELECT cap.goal_id, cap.exploration_id, pn.id, pn.kind, pn.payload
			FROM proof_srcs cap
			JOIN exploration_nodes pn ON pn.id IN (
				SELECT elem::bigint
				FROM jsonb_array_elements_text(cap.payload->'proving_ids') elem
				WHERE elem ~ '^[0-9]+$')
				AND pn.exploration_id = cap.exploration_id
			WHERE cap.kind = $5
			  AND cap.payload->>'subtype' = $7
			  AND jsonb_typeof(cap.payload->'proving_ids') = 'array'
		)
		SELECT DISTINCT u.id, COALESCE(f.task_id, 0), BTRIM(s.source_traffic_id)
		FROM universe u
		JOIN findings f ON f.node_id = u.id
		JOIN finding_traffic_bindings b ON b.finding_id = f.id
		JOIN traffic_evidence_snapshots s ON s.id = b.snapshot_id
		CROSS JOIN LATERAL (SELECT LOWER(BTRIM(REGEXP_REPLACE(
			SPLIT_PART(SPLIT_PART(SPLIT_PART(REGEXP_REPLACE(COALESCE(s.url, ''),
				'^[A-Za-z][A-Za-z0-9+.-]*://', ''), '/', 1), '?', 1), '#', 1),
			'^.*@', ''))) AS hostport) hp
		CROSS JOIN LATERAL (SELECT RTRIM(CASE WHEN LEFT(hp.hostport, 1) = '['
			THEN SPLIT_PART(SUBSTRING(hp.hostport FROM 2), ']', 1)
			ELSE SPLIT_PART(hp.hostport, ':', 1) END, '.') AS snap_host) sh
		WHERE u.kind = $4
		  AND NOT (LOWER(BTRIM(COALESCE(f.status, ''))) = ANY($6::text[]))
		  AND (LOWER(BTRIM(b.role)) IN ('proof', 'verification')
		       OR (LOWER(BTRIM(b.role)) = 'supporting'
		           AND NOT EXISTS (
		               SELECT 1 FROM finding_traffic_bindings b2
		               WHERE b2.finding_id = f.id
		                 AND LOWER(BTRIM(b2.role)) IN ('proof', 'verification')
		           )))
		  AND BTRIM(COALESCE(s.source_traffic_id, '')) <> ''
		  AND sh.snap_host <> ''
		  AND EXISTS (
			SELECT 1
			FROM assets a
			CROSS JOIN LATERAL (SELECT LOWER(BTRIM(REGEXP_REPLACE(
				SPLIT_PART(SPLIT_PART(SPLIT_PART(REGEXP_REPLACE(COALESCE(a.url, ''),
					'^[A-Za-z][A-Za-z0-9+.-]*://', ''), '/', 1), '?', 1), '#', 1),
				'^.*@', ''))) AS hostport) ahp
			CROSS JOIN LATERAL (SELECT RTRIM(CASE WHEN LEFT(ahp.hostport, 1) = '['
				THEN SPLIT_PART(SUBSTRING(ahp.hostport FROM 2), ']', 1)
				ELSE SPLIT_PART(ahp.hostport, ':', 1) END, '.') AS asset_host) ah
			WHERE a.id IN (
				SELECT elem::bigint
				FROM jsonb_array_elements_text(
					CASE WHEN jsonb_typeof(f.asset_ids) = 'array'
					     THEN f.asset_ids ELSE '[]'::jsonb END) elem
				WHERE elem ~ '^[0-9]+$')
			  AND (sh.snap_host = LOWER(RTRIM(BTRIM(COALESCE(a.domain, '')), '.'))
			    OR sh.snap_host = LOWER(RTRIM(BTRIM(COALESCE(a.ip, '')), '.'))
			    OR sh.snap_host = ANY (SELECT LOWER(RTRIM(BTRIM(bd), '.'))
			                            FROM unnest(COALESCE(a.bound_domains, '{}'::text[])) bd)
			    OR sh.snap_host = ah.asset_host
			    OR (a.type = 'root_domain'
			        AND LOWER(RTRIM(BTRIM(COALESCE(a.domain, '')), '.')) <> ''
			        AND RIGHT(sh.snap_host,
			              LENGTH(LOWER(RTRIM(BTRIM(COALESCE(a.domain, '')), '.'))) + 1)
			            = '.' || LOWER(RTRIM(BTRIM(COALESCE(a.domain, '')), '.'))))
		  )`,
		candidateIDs, RelProves, KindGoal, KindFinding, KindFact, GoalInvalidatingFindingStatuses, FactSubtypeCapability)
	if err != nil {
		return nil, err
	}
	type findingProofs struct {
		taskID     int64
		trafficIDs []string
	}
	byNode := map[int64]*findingProofs{}
	var nodeOrder []int64
	for rows.Next() {
		var nodeID, taskID int64
		var tid string
		if err := rows.Scan(&nodeID, &taskID, &tid); err != nil {
			rows.Close()
			return nil, err
		}
		fp := byNode[nodeID]
		if fp == nil {
			fp = &findingProofs{taskID: taskID}
			byNode[nodeID] = fp
			nodeOrder = append(nodeOrder, nodeID)
		}
		fp.trafficIDs = append(fp.trafficIDs, tid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	for _, fNodeID := range nodeOrder {
		fp := byNode[fNodeID]
		if fp.taskID <= 0 || len(fp.trafficIDs) == 0 {
			continue
		}
		suspected, err := decoyChecker(ctx, fp.taskID, fp.trafficIDs)
		if err != nil {
			if errors.Is(err, ErrTrafficExchangeNotFound) {
				continue
			}
			return nil, err
		}
		allSuspected := true
		for _, tid := range fp.trafficIDs {
			if suspected[tid] == "" {
				allSuspected = false
				break
			}
		}
		if allSuspected {
			excluded = append(excluded, fNodeID)
		}
	}
	return excluded, nil
}

// SetFindingStatusTx updates a finding's status and registers a status-change delivery
// event inside the **caller's transaction**.
//
// Factored into a transaction-level function so all status-changing paths share the same
// SetFindingStatusTx updates one finding's status inside the caller's
// transaction, with the node mirror and goal-reopening side effects.
//
// Returns from=status before the change, found=whether the finding exists,
// changed=whether the status really changed.
func SetFindingStatusTx(ctx context.Context, tx *sql.Tx, id int64, status string) (from string, found bool, changed bool, err error) {
	return setFindingStatusTx(ctx, tx, id, status, nil)
}

func setFindingStatusTx(ctx context.Context, tx *sql.Tx, id int64, status string, decoyChecker DecoyTrafficChecker) (from string, found bool, changed bool, err error) {
	var nodeID sql.NullInt64
	// The row lock is what the update needs; only status and the node mirror
	// are read. (The wider select served the removed notification event.)
	scanErr := tx.QueryRowContext(ctx, `SELECT status, node_id FROM findings WHERE id=$1 FOR UPDATE`, id).
		Scan(&from, &nodeID)
	if scanErr == sql.ErrNoRows {
		return "", false, false, nil
	}
	if scanErr != nil {
		return "", false, false, scanErr
	}
	found = true
	if from == status {
		// No side effects when the status did not really change: resubmitting the
		// same value or idempotent replays stay a no-op.
		return from, true, false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE findings SET status=$2 WHERE id=$1`, id, status); err != nil {
		return from, true, false, err
	}
	if nodeID.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE exploration_nodes
			SET payload = jsonb_set(payload, '{status}', to_jsonb($1::text))
			WHERE id = $2`, status, nodeID.Int64); err != nil {
			return from, true, false, err
		}
		if FindingStatusInvalidatesGoal(status) {
			if err := reopenGoalsProvedByNodeTx(ctx, tx, nodeID.Int64, decoyChecker); err != nil {
				return from, true, false, err
			}
		}
	}
	return from, true, true, nil
}

// placeholders generates $n placeholder strings starting at start plus the matching
// args, for use in IN (...). E.g. start=3, ids=[7,8] → "$3,$4", [7,8].
// (Kept from the removed notification_delivery.go; other db files build IN-lists
// with it.)
func placeholders(start int, ids []int64) (string, []any) {
	ph := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		ph = append(ph, fmt.Sprintf("$%d", start+i))
		args = append(args, id)
	}
	return strings.Join(ph, ","), args
}

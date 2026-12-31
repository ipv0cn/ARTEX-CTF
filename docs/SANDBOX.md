# Execution model and network egress policy

> **The per-task container sandbox has been removed.** `artex-runner`, `artex-worker`,
> `artex-egress-proxy`, `artex-exec-wrap`, `artex-mcp-bridge` and `artex-nmap` are gone, and with
> them the `ARTEX_SANDBOX` / `ARTEX_SANDBOX_INTERACTIVE_SHELL` switches and `SandboxRequired()`.
> There is no per-task worker container, per-task egress proxy or per-task network, and there is no
> supported way to re-enable that isolation. The deployment is a single container
> (`docker-compose.yml`: `postgres` and `artex`, plus the opt-in `ghidra` profile), and no container
> mounts the host Docker socket.

## What runs where

- **Panel (`artex`)**: API, UI, DB-only tools (`report_finding`, `insert_assets`, `record_fact`),
  agent loops, and the agent commands themselves. Bash, `py_exec`, the interactive shell, custom
  tools and local stdio MCP servers run as child processes of the panel under the unprivileged
  executor uid/gid set by `-exec-uid`/`-exec-gid` (default 10001). Only a run's own directory and
  `<data>/exec-home` are writable by them, and the executor cannot create, rename or remove
  entries above its run directory (see [SECURITY.md](../SECURITY.md#executor-isolation)).
  **In this mode the container is the boundary**: a command that runs arbitrary code can reach
  whatever the container can reach on the network.
- **Network egress decisions** live in the panel, not in a helper container: the target gate,
  the command intercept rules, `never` lists, operator-approved task scope and the egress policy
  for panel-executed target tools. They constrain the platform's *tools*; they are not a
  syscall-level network jail for an arbitrary binary the agent starts.

## Retained shared security types (`sandbox/`)

The `sandbox/` package no longer runs containers; it holds the shared types the rest of the code
still enforces:

- `EgressPolicy` (allow domain/exact-host/CIDR, optional per-entry `:port`, deny rules, never
  ranges) with its validation and dial path (`policy.go`, `types.go`, `validate.go`);
- `Never` — the hard-denied ranges independent of scope (`never.go`): loopback,
  link-local, cloud metadata, multicast, the management-network ranges and their NAT64/6to4 forms;
- `adbfilter` (`adbfilter.go`, `adbproto.go`, `adb_allow.go`) and `adbproto` — the ADB control-stream
  filter and allowlist checks used for ADB endpoint handling;
- `EgressLogger` for JSONL egress audit entries.

They are imported by the target gate, egress-deny and intercept code, `db`, `enrich`, coverage
frontier and the panel-side dialers.

## Egress policy for panel-executed tools

Tools that dial the target from the panel process — `RawHTTP`, `RaceHTTP`, `DesyncProbe`,
`WAFDifferential`, `AuthMatrix`, `WebFetch`, `verify_graphql`, `verify_jwt_oidc`, `cve_lookup`,
target health probes, target fingerprints, clean-room replay and finding proof replay — obtain the
task's policy with `agent.SandboxEgressPolicy(ctx)` and dial through
`agent.SandboxScopeDialContext(...)`. The policy is built from the task's **operator-approved**
`task_scope` rows (`approved_by_operator = true` and not expanded — see `db.TaskEgressGrants`) plus
the enabled block rules, reloaded at dial time so a stale grant cannot be reused. Each connection is
checked against scope, block/deny rules, the never list and the `:port` restriction, then pinned to
the approved address (no rebinding window) and logged.

- **Never list** (independent of scope): loopback, link-local, metadata endpoints, the
  management-network ranges `100.64.0.0/10` and `fd7a:115c:a1e0::/48` with their mapped/NAT64/6to4
  forms, and host-interface addresses of the host a service may answer on; broad scopes such as
  `0.0.0.0/0` do not open them. See
  [management-network destinations](../SECURITY.md#management-network-destinations).
- **Recording proxy**: with traffic capture on, `WebFetch` and http tools with
  `use_recording_proxy` go through the recording proxy (`traffic.ProxyAddr()`, `127.0.0.1:8788` by
  default) via a pin registered at startup (`agent.SetSandboxRecordingProxy`). The policy is
  checked before the proxy is asked and again at the pinned upstream hop (`traffic.PinUpstream`).
  `ARTEX_EGRESS_UPSTREAM_PROXY` on the panel sends the recording proxy's allowed upstream
  connections through one HTTP/HTTPS/SOCKS5 proxy; `traffic/capture.go` reads it and it fails
  closed (a `502`, never a direct fallback).
- **No scope drift (`approved_by_operator`)**: only operator-approved `task_scope` rows and
  operator `task_intercept_rules` grant egress in this policy. Agent-added (`add_task_scope`),
  auto-added (`insert_assets`) and expanded rows are coverage-only. Tasks with no approved scope
  deny target egress by default (`task_scope_egress` stays fail-closed).
- **No silent widening**: a port-restricted row (`port > 0`) covers only that exact port and never
  a whole host; agent additions and Turbo promotions for another port or the whole host stay
  unapproved.
- **Target gate**: operator scope grants in `TaskEgressGrants` carry `Port`; a port-restricted
  grant covers only tool calls targeting that exact port. Calls on another port or without a
  matching port still stop at the target gate.
- **Coverage & asset accounting**: when the declared scope for a host or IP contains only
  port-restricted rows, endpoints on other ports of that host are out of in-scope coverage
  (`TaskCoverage`, `BuildCoverageGraph`, `ListUntestedAssets`); a portless row (`port=0`) covers
  all ports as before.

### Port-level task scope

Network task-scope entries (`ip`, `cidr`, `subdomain`, `exact_host`) optionally restrict access
to a single TCP port (`1..65535`); `0`/omitted keeps host-wide scope.

| Input | Stored scope | Permitted destinations |
|---|---|---|
| `10.0.0.2` or `10.0.0.2/32` | `kind="ip"`, `net="10.0.0.2/32"`, `port=0` | `10.0.0.2` on any port |
| `10.0.0.2:19321` | `kind="ip"`, `net="10.0.0.2/32"`, `port=19321` | `10.0.0.2` on port `19321` only |
| `[2001:db8::1]:8443` | `kind="ip"`, `net="2001:db8::1/128"`, `port=8443` | `2001:db8::1` on port `8443` only |
| `10.0.0.0/24:8080` | `kind="cidr"`, `net="10.0.0.0/24"`, `port=8080` | `10.0.0.0/24` on port `8080` only |
| `api.example.com:8443` (`subdomain`) | `kind="subdomain"`, `domain="api.example.com"`, `port=8443` | that name and subdomains on port `8443` only |
| `api.example.com:8443` (`exact_host`) | `kind="exact_host"`, `domain="api.example.com"`, `port=8443` | that exact host on port `8443` only |

`POST /api/tasks/{id}/scope` also accepts an optional integer `"port"` (`1..65535`); if both the
value and the field carry a port they must match. Ports outside `1..65535` and ports on non-network
kinds (`icp`, `keyword`, `app`) are rejected.

## Operator scope writers

| Write path | Sets `approved_by_operator` | Notes |
|---|---|---|
| `POST /api/tasks/{id}/scope` (`AddOperatorScope`) | `true` | Operator API/UI; promotes an unapproved coverage row if present |
| `POST /api/tasks/{id}/retarget` (`db.RetargetTask`) | `true` | Operator retarget to a newly provisioned host |
| `add_task_scope` (`AddAgentScope`) | `false` | Agent coverage-only |
| `insert_assets`, worker intent target assets (`AddAutoScopeWithReason`) | `false`; `true` in a Turbo task only when `shouldTurboPromote` allows the row (inside the operator-approved scope, no block rule matches, not a hard-denied prefix) | Auto-added (`source='auto'`), coverage-only unless Turbo promotes an entry already covered by operator-approved scope |
| Archive restore (`restoreTaskScopes`) | preserved (`false` if absent) | Post-0023 archives keep `approved_by_operator`; legacy pre-0023 archives default to `false` (fail-closed) |

## Target-gate approval vs. task egress

Target-gate approval only clears the tool-call approval gate. Worker/tool egress for the
panel-executed target tools still requires an operator-approved Task Scope entry
(`POST /api/tasks/{id}/scope`) or a task allow rule. This is surfaced rather than failing silently:
`POST /api/intercept/pending/{id}/decide` (and `batch-decide`) accept `allow_egress: true`, which
writes an operator-approved scope row for the pinned host (and for each displayed address) in the
same transaction as the approval; Turbo does the same only for entries already inside
operator-approved scope. See the `allow_egress` semantics in the API docs and the task scope
writer table above.

## Reading the enforced egress view

`GET /api/tasks/{id}/egress` (operator auth) reports the task's egress policy (`domains`/`cidrs`
derived from operator-approved task scope and operator task allow rules), the count of task allow
rules that also grant egress, whether `/app/data/egress-audit/<id>/egress.jsonl` exists
(`audit_written`, `audit_size`, `audit_mtime`) and the most recent decision lines (`entries`:
task, time, host, port, resolved address, protocol, decision, bytes), with `entries_truncated` when
older lines were cut. Degraded reads stay `200` (missing audit file: `audit_written=false`; failed
scope read: `scope_error`). The task Overview tab renders this in its `Task egress` card.

## Migration `0023`

- `0023_task_scope_operator_approval.sql` adds `task_scope.approved_by_operator` (default `FALSE`)
  and backfills `TRUE` for existing `source='manual'` rows.
- Agent- and auto-added scopes stay `approved_by_operator = FALSE` (coverage-only) and must be
  re-approved once via the Task Scope UI (`POST /api/tasks/{id}/scope`) to grant egress.

## Removed surfaces

The old document described `artex-runner`, per-task `artex-worker`/`artex-egress-<id>` containers,
`artex-exec-wrap` process control, worker memory limits/profiles, heavy task scheduling, per-task
MCP containers, the panel-dial channel and Kubernetes/Docker sandbox backends. All of that code
(and the `ARTEX_SANDBOX*`, `ARTEX_RUNNER_*`, `ARTEX_DOCKER_SOCK`, `ARTEX_CAPTURE_*`,
`ARTEX_WORKER_*`, `ARTEX_PAUSED_SANDBOX_IDLE_WAIT`, `ARTEX_EGRESS_NET` variables) is removed.
See [LANDLOCK.md](LANDLOCK.md) for what remains of `path_access`, and the CHANGELOG for the
removal entry.

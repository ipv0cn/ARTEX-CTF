# Execution backend decision (historical): bubblewrap plan and the Docker sandbox are both retired

Status: **superseded and now obsolete**. Reconciled 2026-12-31 against `389c82d6`.

The historical filename is retained so existing PR/issue links keep working.
Companion: [scope/audit design and completion matrix](managed-execution-scope-and-audit.md).

## What happened

1. The original plan proposed a Go/bubblewrap execution backend. It was superseded by the
   upstream Docker sandbox (`artex-runner` + per-task `artex-worker`/`artex-egress-proxy`
   containers), which this page described in earlier revisions.
2. The owner then decided that mounting the host `docker.sock` into any container hands out host
   root, and that the per-task container sandbox is not kept: commit `3eefc317` removed the
   Docker socket mount and the runner services from Compose, and `389c82d6` removed the sandbox
   runtime, runner, worker/egress-proxy images, `artex-exec-wrap`, `artex-mcp-bridge`,
   `artex-nmap` and the `ARTEX_SANDBOX*` switches (`SandboxRequired()` is gone).
3. ARTEX is a single-container deployment: `postgres` and `artex` (plus the opt-in `ghidra`
   profile). Agent commands run inside the `artex` container under the restricted executor uid;
   the container is the boundary. There is no supported way to re-enable per-task container
   isolation.

## What replaces it

- Execution model and the retained network egress policy:
  [SANDBOX.md](SANDBOX.md).
- Filesystem path approvals (`path_access`) and what remains of the Landlock policy model:
  [LANDLOCK.md](LANDLOCK.md).
- Stdio MCP servers now run as panel child processes: [MCP-CONTAINERS.md](MCP-CONTAINERS.md).
- Isolation and its honest limits: [SECURITY.md](../SECURITY.md).
- Scope/audit design status against the current code:
  [managed-execution-scope-and-audit.md](managed-execution-scope-and-audit.md).

The previous revisions of this page (and the earlier upstream design it links to) are history,
not instructions. A future alternative execution backend requires a concrete unmet need and
separate owner acceptance; do not reintroduce a container sandbox by default.

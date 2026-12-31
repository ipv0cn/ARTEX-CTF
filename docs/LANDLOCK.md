# Filesystem path approvals (`path_access`) and the Landlock policy model

> **Kernel Landlock enforcement of commands was removed with the sandbox runtime.** `artex-runner`,
> `artex-worker` and `artex-exec-wrap` no longer exist, so no shipped component applies a Landlock
> policy to Bash or `py_exec` processes: commands run as local child processes of the panel under
> the restricted executor uid, and the `ARTEX_SANDBOX*` / `ARTEX_LANDLOCK` switches are gone.
> What remains is the `landlock/` package (the policy model and kernel helpers) and the task
> `path_access` approval workflow, which records and evaluates filesystem grant requests.

## What remains

- `landlock/`: the policy model (`Policy`, `Rule`, `Access`, `Manifest`, `Effective`, `Validate`),
  path-grant validation (`ValidateGrantPath`), the `path_access` tool definition
  (`PathAccessToolDefinition`), the kernel helpers (`ABI`, `Restrict`, ABI right tables) with their
  Linux tests, and the degraded/refused notice strings. `Restrict` is exercised by the package's
  own kernel tests; no runtime caller invokes it for agent commands any more.
- `sandbox.PathGrant.LandlockRule()`: turns an approved row into a `landlock.Rule` so the
  `path_access` result can report the `effective` rights.
- `db.TaskPathScope` / `task_path_scope` table, the `/api/tasks/{id}/path-scope` API, and archive
  restore of the rows.
- `agent`'s `path_access` tool and its operator/LLM review flow.

## The `path_access` tool

The model declares a directory a script needs, with read or write access. The request is stored as
a `task_path_scope` row and reviewed:

- a valid request is first reviewed by the platform's configured LLM fallback judge; an `allow`
  records the grant immediately,
- every other outcome (`ask`, `deny`, judge disabled or unavailable) stays **pending** for an
  operator, and the tool result says so and points at
  `GET /api/tasks/{id}/path-scope` (the operator approves with `POST`, deletes with `DELETE`),
- agent-requested rows are coverage/record only until an operator approves them
  (`approved_by_operator`); an approved row's `effective` rights are reported back in the tool
  result.

Path validation rejects unsafe paths (`ValidateGrantPath`), rows are per task and survive archive
restore. The tool description and schema come from `landlock.PathAccessToolDefinition()` so the
wording the model reads cannot drift from the policy model.

## Honest limits in single-container mode

- No process-level filesystem jail is applied to agent commands. The executor uid/gid
  (`-exec-uid`/`-exec-gid`, default 10001) plus run-directory permissions
  (`<data>/tasks/<id>/...`, `<data>/exec-home`) are the filesystem boundary; `keys/`, the config
  file and the MITM CA key are root-only and not readable by the executor.
- A `path_access` approval is an audited operator decision and a record of intent; it does not
  widen the container's own filesystem, and it does not change what a command can read or write
  beyond the executor's permissions.
- The former `ARTEX_LANDLOCK` modes (`enforce`/`required`/`off`), worker allowlist
  (`WorkerPolicy`/`WorkerWritableDirs`), runner health (`GET /v1/health`) and Docker/Kubernetes
  policy backends are removed. `WorkerPolicy` remains as a policy helper in the package.
- Host-level SELinux labelling of the bind mounts is still the operator's concern; see
  [INSTALL.md](../INSTALL.md).

See [SANDBOX.md](SANDBOX.md) for the execution model and the network egress policy.

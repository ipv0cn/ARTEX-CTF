# stdio MCP servers (single-container mode)

> **The per-task MCP container runtime was removed with the sandbox.** `artex-runner`,
> `artex-mcp-bridge`, `artex-exec-wrap`, the runner `mcp-profiles` file
> (`ARTEX_MCP_PROFILES_FILE`) and the MCP memory budget (`ARTEX_MCP_MEMORY_BUDGET_MIB`) are
> gone. There is no per-task container, no memory/PID limit per MCP and no per-task network for
> MCP servers.

## How a stdio MCP server runs now

A stdio MCP server is started as a child process of the panel (`artex`), as Bash is: under the
restricted executor uid/gid (`-exec-uid`/`-exec-gid`, default 10001) with the scrubbed environment,
and with the task's run directory as its working directory. The server is registered in the MCP
management page with its command, arguments and environment, which are used as given. HTTPS/SSE
MCP servers keep using the remote HTTP transport as before.

Consequences to keep in mind:

- The MCP process is inside the same container as the panel. It has the container's filesystem
  view (subject to the executor's permissions) and the container's network access; the task's
  operator-approved scope and the target gate constrain the agent's *tools*, not an arbitrary
  stdio server's own network calls. Install only servers you trust to run inside that boundary.
- The server's environment is the operator-configured one (credential-style names are not
  blocked for a server the operator configures). Do not put panel secrets in it.
- SQLite/analysis state under the task directory survives a short restart of the server; a
  transport or deadline failure resets the client session, not the task files. Calls are not
  replayed automatically.

## Android ADB build target

`docker/Dockerfile.android` keeps the Android/ADB build targets. The `artex-adb`,
`artex-adb-broker` and `artex-adb-relay` commands still exist; the ADB control-stream filter is
in `sandbox/adbfilter.go`, `sandbox/adbproto.go` and `sandbox/adb_allow.go`, and
`ARTEX_ADB_ENDPOINTS` / `ARTEX_ADB_SERIAL` are still read by the panel (see the ADB notes in
[the CHANGELOG](../CHANGELOG.md) and the `adb_*` tools). The previous worker/REA MCP container
examples no longer apply.

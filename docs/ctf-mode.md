# CTF / lab mode

`"task_mode": "ctf"` is for a target you own in an isolated lab: a CTF box, a training
application, a benchmark container. It works towards the goals like the default `goal`
mode, without the pacing rules that protect a production target and that cost time on a
target nobody else uses. It is opt-in per task and fixed when the task is created.
`task_mode` accepts `goal` (the default) and `ctf` only; the former `coverage` mode and
its frontier/coverage gates were removed in `fd4da760`.

Select it as **CTF / lab** in the task form, or create the task through the API:

```json
{
  "description": "lab box",
  "goal": "Read the flag of the lab application at http://10.0.0.5:8080/ and record it as evidence of the exploited flaw.",
  "task_mode": "ctf"
}
```

## What changes

Defaults, each of which the request can still set:

| Field | `goal` | `ctf` |
| --- | --- | --- |
| `plan_quiet_mode` | `true` | `false`: the planner looks at every finished worker |
| `skip_goal_decomposition` | `false` | `true`: the goal, as typed, is the single goal and no model call precedes the first round |

Off for the task:

- the lease that lets one intent at a time change a host (`ARTEX_STATEFUL_GUARD`);
- the not-found storm (`ARTEX_NOT_FOUND_STORM`);
- `gate_constant` facts, which close a hypothesis after several identical answers, and the
  strict variant of that rule, also when `ARTEX_GATE_CONSTANT_STRICT` is set;
- the planner's reminder about facts that no finding reports;
- the automatic run of the `reporter` agent, on every trigger. You can still ask it for a
  report in the chat.

Without the reporter nobody binds traffic to a finding afterwards. A worker therefore gives
`traffic_refs` itself in `report_finding`, or the planner proves the goal with an observed
fact tied to a recorded tool result. What counts as proof is the same as in the other modes.

`ctf` mode no longer changes anything else: the coverage/frontier completeness gate,
stagnation warnings, the host-ban pause, the Bash hot-loop preemption and the hypothesis
tournament were removed with the rest of the pacing/research code (`fd4da760`).

## Let the seed intent work alone first

With `seed_first_intent`, the first asset batch or finding of the seed intent wakes the
planner while the seed is still running. `bootstrap_grace_seconds` on `POST /api/tasks` (0 to
600) holds that wake back for that many seconds, so that the seed can finish a direct solution
before the planner starts other work. The end of the seed, the end of the window, an
out-of-band callback or an operator hint ends the wait at once. Any other event that does not
come from the writes of the seed also wakes the planner as usual. A finding made in the
meantime is reported to the planner in its next round.

The default is 0, no wait, in every mode and in `ctf` mode too: a seed that is stuck after its
first write would keep the planner waiting. A value of 120 to 180 helps when the target is
small and one worker can probably solve it alone. The window starts when a worker claims the
seed intent, so a seed that runs again, for example after a pause or a restart, gets a new one.
A run that starts with an operator's reply to the seed has none. The heartbeat
(`plan_heartbeat_seconds`, at least 600 unless the server sets a lower floor) keeps running
during the window and wakes the planner as usual.

## What stays

Every security boundary applies as in the other modes: the task scope, the target gate and
its approvals, intercept rules, the egress and private-address policy, authentication, the
masking of secrets and the login guard. (The per-task container sandbox was removed in
`389c82d6`; agent commands run in the `artex` container under the restricted executor uid.)

Two other rules stay as well: the slow-down on a host that answers with rate limits
(`ARTEX_TARGET_BACKOFF`), and the token, turn and time limits.

## Where these branches live

The mode is fixed per task at creation (`db.TaskModeCTF = "ctf"`) and read in a handful of
places; the list below is the audit map for the rules above (as of this revision):

| Rule | Code |
|---|---|
| Defaults: no quiet mode, skip goal decomposition | `db/tasks.go` (`quietMode`), `server/server.go` (`skipGoals`) |
| Stateful guard lease off | `server/engine.go` (`t.ctf()`) |
| Not-found storm off | `server/manager.go` (`m.traffic.SetRelaxedTasks(m.ctfTask)`) → `traffic/recon.go` |
| `gate_constant` and its strict variant off | `agent/ctf_mode.go` (`setCTFMode`, `ctfGateHooks`); entered from the worker/planner hooks |
| Planner's "facts without a finding" reminder off | `agent/ctf_mode.go` (`plannerLookup`) |
| Automatic reporter run off | `server/conversations.go`; no-reporter finding note in `agent/ctf_mode.go` and `agent/tools.go` |
| `WithCTFMode` context injection | `server/engine.go` |

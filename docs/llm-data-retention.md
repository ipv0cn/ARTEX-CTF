# LLM data retention

ARTEX writes model-call usage to its own PostgreSQL database and keeps
transcripts, activity and diagnostics in PostgreSQL and under the data
directory. A hosted model provider's retention policy applies to the data it
handles.

## Model-call tables

| PostgreSQL table | What ARTEX stores |
| --- | --- |
| `llm_usage` | Always written: timestamp, task and exploration IDs, worker, model and profile, call status and latency, and input, output, and cache token counts. This ledger contains no prompt or reply text. |
| `llm_records` | Legacy table, no longer written. The LLM recording feature was removed, so this table receives no new rows in a new database. Old databases keep their existing rows. |
| `llm_context` | Legacy table, no longer written. The context-size telemetry was removed. |

The `llm_records` and `llm_context` tables and their migrations are kept so old
databases open without a migration; a database operator may drop them by hand
once their historical rows are no longer needed.

## Transcripts, activity, diagnostics, and trace exports

- Task and chat transcripts live under `<data-dir>/transcripts`. They can
  contain user messages, assistant replies, and tool activity.
- Task activity in PostgreSQL (`activity`) and chat activity
  (`conversation_activities`) can include replies, model reasoning, and tool
  calls and results. Chat activity also stores user messages.
- The `/btw` side-question feature stores the latest parent context snapshot
  and any replay summaries in `side_question_sessions`. It stores question and
  answer text in `side_question_requests`.
- With experimental noa compression enabled, ARTEX keeps originals under
  `<data-dir>/noa/<session>`. For a standalone chat, the directory is
  `<data-dir>/noa/chat-conv-<id>`.
- Backend diagnostics in PostgreSQL (`server_logs`) can include LLM retry or
  failure messages. Provider errors can contain text from an error response.

OpenTelemetry export is disabled by default. When enabled, tool-call spans
include metadata such as the tool name, conversation and task IDs and token
usage; prompt text is never exported. Reply content needs explicit opt-in and
model reasoning additionally needs `ARTEX_OTEL_CAPTURE_REASONING=true`. See the
[OpenTelemetry settings](OPS.md#2-configuration-precedence).

## Deleting and retaining records

The model-call tables have no built-in age-based expiry. Stop the relevant task
or chat and wait for active calls to finish before manually removing its
records or files.

- **Activity and transcripts.** Deleting a task removes its task activity rows.
  Select **Task files** during task deletion to also remove task transcripts.
  Deleting a standalone chat removes its activity rows and attempts to remove
  command-output spills. Its transcript remains on disk. For manual cleanup,
  remove the chat's `<data-dir>/transcripts/conv-<id>.jsonl` file and matching
  sidechain directory if present. For a task whose files were kept, remove its
  transcript files and directories with the `exp<exploration-id>-` prefix.
- **Chat workspace.** Deleting a standalone chat keeps its workspace at
  `<data-dir>/sessions/conv-<id>/`, including attachments in `uploads/`.
  After active calls finish, remove individual files or delete that chat's
  workspace to remove all its files.
- **Side questions.** Deleting the parent task or standalone chat removes its
  side-question session and request rows. **Clear history** in the side-question
  panel removes the question and answer rows and resets the replay summaries.
  The latest parent context snapshot stays in the session row.
- **Noa originals.** Task and chat deletion leave the compression archive on
  disk. Remove the matching session directories under `<data-dir>/noa` to
  remove those copies.
- **Usage and diagnostics.** Task deletion retains the usage ledger for
  historical accounting. A database operator can prune diagnostics separately.
  The logs page's **Clear** button clears the current view. ARTEX has no
  built-in expiry or removal policy for those rows.
- **Archives and backups.** A task archive can contain database rows and
  transcripts of the task, and a database backup contains whatever rows exist
  at backup time. Treat both as engagement data with the same retention rules.

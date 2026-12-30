// Package llmrec implements a metering decorator for llm.Provider. It
// intercepts every Stream/Complete call, accumulates the usage, and appends
// one lightweight row to the llm_usage ledger in PostgreSQL. No prompt,
// response body, or raw wire data is captured.
package llmrec

import (
	"context"
	"errors"
	"iter"
	"log/slog"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/norma/llm"
	"github.com/Autumn-27/norma/transcript"
)

// errStreamAbandoned marks a stream whose consumer stopped reading before
// message_stop while its context was still live. The call did not complete,
// so it is metered as an error rather than inferred from ctx.Err().
var errStreamAbandoned = errors.New("llmrec: consumer stopped reading before message_stop")

type taskIDContextKey struct{}
type workerContextKey struct{}

// WithTaskID attaches the owning task registry id to an LLM call. Session ids
// are based on exploration ids, which are not interchangeable with task ids.
func WithTaskID(ctx context.Context, taskID string) context.Context {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return ctx
	}
	return context.WithValue(ctx, taskIDContextKey{}, taskID)
}

// TaskIDFrom returns the explicit task registry id attached by the task runtime.
func TaskIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	taskID, _ := ctx.Value(taskIDContextKey{}).(string)
	return strings.TrimSpace(taskID)
}

// WithWorker overrides the agent-lane ("worker") label for an LLM call. The lane
// is normally parsed from the transcript session id (exp<N>-<role>); calls made
// outside the engine's worker/planner sessions — e.g. the intercept fallback judge
// — carry no such session, so they attach their lane explicitly here. This lets the
// usage ledger single out that spend (worker='judge') for the config page.
func WithWorker(ctx context.Context, worker string) context.Context {
	worker = strings.TrimSpace(worker)
	if worker == "" {
		return ctx
	}
	return context.WithValue(ctx, workerContextKey{}, worker)
}

// workerFrom returns the explicit lane override, or "" when none is set.
func workerFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	worker, _ := ctx.Value(workerContextKey{}).(string)
	return strings.TrimSpace(worker)
}

type usageSinkContextKey struct{}
type profileUsageSinkContextKey struct{}

// WithUsageSink attaches a callback that receives the usage of every metered
// call made under ctx — the same value, at the same point, as the llm_usage row.
// The task runtime uses it to meter run budgets.
func WithUsageSink(ctx context.Context, sink func(llm.Usage)) context.Context {
	return context.WithValue(ctx, usageSinkContextKey{}, sink)
}

// WithProfileUsageSink attaches a callback that receives the LLM profile name
// and usage of every metered call made under ctx, at the same point as the
// llm_usage row.
func WithProfileUsageSink(ctx context.Context, sink func(profileName string, usage llm.Usage)) context.Context {
	return context.WithValue(ctx, profileUsageSinkContextKey{}, sink)
}

type stopSinkContextKey struct{}

// WithStopSink attaches a callback that receives the stop reason of every call
// made under ctx that completes normally, once per call, after the provider's
// last event ("" when the provider reported none). The harness keeps the stop
// reason only long enough to decide whether a turn used tools, so a host that
// must tell a provider refusal (Anthropic stop_reason "refusal", or
// finish_reason "content_filter" on OpenAI-compatible endpoints) from an
// ordinary end of turn observes it here.
func WithStopSink(ctx context.Context, sink func(stopReason string)) context.Context {
	return context.WithValue(ctx, stopSinkContextKey{}, sink)
}

// reportStop hands stopReason to the ctx stop sink, if one is attached.
func reportStop(ctx context.Context, stopReason string) {
	if sink, _ := ctx.Value(stopSinkContextKey{}).(func(string)); sink != nil {
		sink(stopReason)
	}
}

// Recorder wraps an llm.Provider and meters every completion call.
type Recorder struct {
	inner llm.Provider
	pg    *db.DB
	model string // model name (from config, not in CompletionRequest)
	prof  string // LLM profile name (from llm_profiles)
}

// Wrap returns a Provider that meters calls into the llm_usage ledger when pg is
// non-nil. profName is the LLM profile name (e.g. "default"); may be empty.
// thinkingType, reasoningEffort and enabled are retained for caller
// compatibility; body recording was removed, so they are unused.
func Wrap(inner llm.Provider, pg *db.DB, model, profName, thinkingType, reasoningEffort string, enabled func() bool) *Recorder {
	_, _, _ = thinkingType, reasoningEffort, enabled
	return &Recorder{inner: inner, pg: pg, model: model, prof: profName}
}

// parseSession extracts task id and worker role from session strings like
// "exp1-worker-i3" → ("1", "worker") or "exp2-planner" → ("2", "planner").
func parseSession(s string) (taskID, worker string) {
	// format: exp<N>-<role>[-suffix]
	if !strings.HasPrefix(s, "exp") {
		return "", ""
	}
	rest := s[3:] // after "exp"
	// split task number
	i := strings.IndexByte(rest, '-')
	if i < 0 {
		return rest, ""
	}
	taskID = rest[:i]
	rest = rest[i+1:]
	// worker role is up to the next '-' (e.g. "worker" from "worker-i3")
	if j := strings.IndexByte(rest, '-'); j >= 0 {
		worker = rest[:j]
	} else {
		worker = rest
	}
	return taskID, worker
}

// Stream implements llm.Provider. It delegates to the inner provider, folds the
// streamed usage (so an echoed input side is counted once), and meters the call.
//
// The session identifier (e.g. "exp1-worker-i3") is carried on ctx by the norma
// harness via transcript.WithSessionID; reading it per-call is race-free even when
// planner and multiple workers share one Recorder instance.
func (r *Recorder) Stream(ctx context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	c := r.beginCall(ctx)

	return func(yield func(llm.StreamEvent, error) bool) {
		var (
			usage      llm.Usage
			stopReason string
			streamErr  error
			complete   bool // message_stop was seen
		)
		finished := false
		finish := func(err error) {
			if finished {
				return
			}
			finished = true
			status := "ok"
			if err != nil {
				status = "error"
			}
			r.recordUsage(ctx, c.taskID, c.expID, c.worker, usage, int(time.Since(c.start).Milliseconds()), status)
		}
		defer func() { finish(ctx.Err()) }()

		for ev, err := range r.inner.Stream(ctx, req) {
			if err != nil {
				streamErr = err
				finish(streamErr)
				if !yield(ev, err) {
					return
				}
				return
			}
			// message_start carries the input side (input + cache) and is added.
			// Since Norma v0.4.7 message_delta also echoes that input side next to the
			// output, so it is folded with llm.Usage.MergeEcho (max on echoed fields,
			// sum on output), as llm.Accumulator does; Add would count the input and
			// cache twice. An output-only delta folds the same either way.
			switch ev.Type {
			case llm.SEMessageStart:
				usage.Add(ev.Usage)
			case llm.SEMessageDelta:
				if ev.StopReason != "" {
					stopReason = ev.StopReason
				}
				usage.MergeEcho(ev.Usage)
			case llm.SEMessageStop:
				complete = true
			}
			if !yield(ev, err) {
				// The consumer stopped early. Decide the status here from what
				// is known, not later in the deferred finish: the call only
				// counts as "ok" if message_stop arrived and ctx is live.
				switch {
				case ctx.Err() != nil:
					finish(ctx.Err())
				case !complete:
					finish(errStreamAbandoned)
				default:
					finish(nil)
				}
				return
			}
		}

		// Stream completed normally.
		reportStop(ctx, stopReason)
		finish(streamErr)
	}
}

// Complete implements the atomic completion path with the same usage metering
// as Stream.
func (r *Recorder) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	c := r.beginCall(ctx)
	msg, stopReason, usage, err := r.inner.Complete(ctx, req)
	if err == nil {
		reportStop(ctx, stopReason)
	}
	status := "ok"
	if err != nil {
		status = "error"
	}
	r.recordUsage(ctx, c.taskID, c.expID, c.worker, usage, int(time.Since(c.start).Milliseconds()), status)
	return msg, stopReason, usage, err
}

type recordedCall struct {
	start  time.Time
	taskID string
	worker string
	expID  int64
}

func (r *Recorder) beginCall(ctx context.Context) *recordedCall {
	c := &recordedCall{start: time.Now()}
	session := transcript.SessionIDFrom(ctx)
	parsedID, worker := parseSession(session)
	if ov := workerFrom(ctx); ov != "" {
		worker = ov
	}
	c.worker = worker
	c.expID = db.ParseExpID(parsedID)
	c.taskID = TaskIDFrom(ctx)
	if c.taskID == "" {
		// Backward compatibility for non-task callers. For task calls, the task
		// runtime always supplies the registry id explicitly.
		c.taskID = parsedID
	}
	return c
}

// recordUsage appends one lightweight metering row to llm_usage (no bodies). Skips
// zero-token calls with no model, which carry nothing worth metering. The ctx
// usage sink (if any) sees these calls even when no PostgreSQL recorder is set
// (r.pg == nil), so a budget also counts calls that are not persisted.
func (r *Recorder) recordUsage(ctx context.Context, taskID string, expID int64, worker string, usage llm.Usage, latencyMs int, status string) {
	if r.model == "" && usage.InputTokens == 0 && usage.OutputTokens == 0 &&
		usage.CacheReadTokens == 0 && usage.CacheWriteTokens == 0 {
		return
	}
	if sink, _ := ctx.Value(usageSinkContextKey{}).(func(llm.Usage)); sink != nil {
		sink(usage)
	}
	if sink, _ := ctx.Value(profileUsageSinkContextKey{}).(func(string, llm.Usage)); sink != nil {
		sink(r.prof, usage)
	}
	if r.pg == nil {
		return
	}
	err := r.pg.InsertLLMUsage(&db.LLMUsage{
		TaskID:        taskID,
		ExplorationID: expID,
		Worker:        worker,
		Model:         r.model,
		ProfileName:   r.prof,
		LatencyMs:     latencyMs,
		InputTokens:   usage.InputTokens,
		OutputTokens:  usage.OutputTokens,
		CacheRead:     usage.CacheReadTokens,
		CacheWrite:    usage.CacheWriteTokens,
		Status:        status,
	})
	if err != nil {
		slog.Error("[llmusage] insert failed", "err", err)
	}
}

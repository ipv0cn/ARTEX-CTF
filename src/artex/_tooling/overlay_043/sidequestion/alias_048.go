// 0.4.8 pclntab names value-receiver methods without the receiver dot
// (Parent.Key -> ParentKey, SideQuestionService.Answer ->
// SideQuestionServiceAnswer). Keep callable aliases so the generated project
// exposes the same names as the release binary.
package sidequestion

import (
	"context"

	"github.com/Autumn-27/norma/llm"
)

// ParentKey is the flattened pclntab name of Parent.Key.
func ParentKey(p Parent) string { return p.Key() }

// ExchangeRunning is the flattened pclntab name of Exchange.Running.
func ExchangeRunning(e Exchange) bool { return e.Running() }

// SideQuestionServiceAnswer is the flattened pclntab name of
// SideQuestionService.Answer.
func SideQuestionServiceAnswer(s SideQuestionService, ctx context.Context, req llm.CompletionRequest, streaming bool, update func(Answer)) (Answer, error) {
	return s.Answer(ctx, req, streaming, update)
}

// SideQuestionServiceRespond is the flattened pclntab name of
// SideQuestionService.Respond.
func SideQuestionServiceRespond(s SideQuestionService, ctx context.Context, snapshot Snapshot, question string, replay Replay, options ContextOptions, update func(Answer, ContextInfo)) (Answer, ContextInfo, error) {
	return s.Respond(ctx, snapshot, question, replay, options, update)
}

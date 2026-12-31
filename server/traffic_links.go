package server

import (
	"strings"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/traffic"
)

// bashLoopHooks registers the Bash calls of an intent with the recording proxy.
func bashLoopHooks(tr *traffic.Traffic) agent.BashLoopHooks {
	return agent.BashLoopHooks{Begin: func(taskID string, intentID int64, cancel func()) agent.BashLoopSession {
		call := tr.BashLoopGuard().BeginBashCallForIntent(taskID, intentID, cancel)
		if call == nil {
			return agent.BashLoopSession{}
		}
		tok := call.Token()
		return agent.BashLoopSession{
			CallToken: tok,
			ProxyURL: func(rawURL string) string {
				return tr.BashCallProxyURL(rawURL, taskID, tok)
			},
			Command: func(command string) { tr.ObserveBashCommand(call, command) },
			Finish:  call.Finish,
		}
	}}
}

// filterStaleTransientHints dropped replayed target-health hints whose outage
// had recovered or was superseded. Target health tracking was removed with the
// noise/throttle tier, so there is no outage state to filter against.
func (e *Engine) filterStaleTransientHints(evs []agent.TriggerEvent) []agent.TriggerEvent {
	return evs
}

func oneLineBounded(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		s = s[:max]
	}
	return s
}

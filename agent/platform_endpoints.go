package agent

import "github.com/Autumn-27/artex/intercept"

// isADBEndpoint reports whether v names a configured ADB platform endpoint.
func isADBEndpoint(v string) bool {
	return intercept.IsADBEndpoint(v)
}

// notPlatformEndpoint drops an operator-configured ADB platform endpoint from
// auto-discovered scope entries: it is infrastructure, not a target.
func notPlatformEndpoint(v string) string {
	if isADBEndpoint(v) {
		return ""
	}
	return v
}

package server

import (
	"slices"
	"strings"

	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

const (
	mcpUnconfiguredProfilePrefix = "unconfigured: "
	mcpUnconfiguredProfileMsg    = "no administrator runtime profile configured on the sandbox runner"
)

func isMCPNoRuntimeProfileErr(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "has no administrator runtime profile")
}

func isMCPUnconfiguredErr(errStr string) bool {
	s := strings.TrimSpace(errStr)
	return strings.HasPrefix(s, mcpUnconfiguredProfilePrefix) ||
		strings.Contains(s, "has no administrator runtime profile")
}

// syncMCPToolCache persists discovered tool names/descriptions to mcp_tools_cache
// when the live tool set differs from the cached list, so task-scoped stdio MCPs
// report their real tool count in mcp_status and the UI.
func syncMCPToolCache(save func(int64, []db.MCPTool) error, m *db.MCPServer, ts []actool.CoreTool) bool {
	if save == nil || m == nil || m.ID <= 0 {
		return false
	}
	tools := make([]db.MCPTool, 0, len(ts))
	liveNames := make([]string, 0, len(ts))
	for _, t := range ts {
		tools = append(tools, db.MCPTool{Name: t.Name(), Description: t.Description()})
		liveNames = append(liveNames, t.Name())
	}
	slices.Sort(liveNames)
	cachedNames := append([]string(nil), m.Tools...)
	slices.Sort(cachedNames)
	if slices.Equal(cachedNames, liveNames) {
		return false
	}
	_ = save(m.ID, tools)
	return true
}

// handleMCPToolsListError records a tools/list error without spamming repeated
// runtime failure logs for stdio MCPs that simply have no administrator runtime
// profile configured.
func handleMCPToolsListError(
	m *db.MCPServer,
	err error,
	updateHealth func(int64, bool, string) error,
	logFail func(name, stage string, err error),
	logSkip func(format string, args ...any),
) {
	if m == nil || err == nil {
		return
	}
	if isMCPNoRuntimeProfileErr(err) {
		alreadyUnconfigured := m.LastConnectErr != nil && isMCPUnconfiguredErr(*m.LastConnectErr)
		if !alreadyUnconfigured && logSkip != nil {
			logSkip("[mcp] %s skipped: %s", m.Name, mcpUnconfiguredProfileMsg)
		}
		if updateHealth != nil {
			_ = updateHealth(m.ID, false, mcpUnconfiguredProfilePrefix+mcpUnconfiguredProfileMsg)
		}
		return
	}
	if logFail != nil {
		logFail(m.Name, "tools/list", err)
	}
	if updateHealth != nil {
		_ = updateHealth(m.ID, false, "tools/list: "+err.Error())
	}
}

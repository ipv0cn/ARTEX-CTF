// POST /api/kb/clear — wipe the local knowledge base after a typed confirmation.
package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (r *Server) kbClear(w http.ResponseWriter, req *http.Request) {
	client := r.kb
	if client == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "知识库未启用"})
		return
	}
	var payload struct {
		Confirm string `json:"confirm"`
	}
	if err := decode(req, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if strings.TrimSpace(payload.Confirm) != "清空知识库" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请把确认文字原样输入：清空知识库"})
		return
	}
	before, _ := client.Stats()
	if _, err := client.ClearAll(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "清空失败: " + err.Error()})
		return
	}
	pocsDir := filepath.Join(client.Dir(), "pocs")
	entries, err := os.ReadDir(pocsDir)
	if err != nil && !os.IsNotExist(err) {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "清空失败: " + err.Error()})
		return
	}
	if err := os.RemoveAll(pocsDir); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "清空失败: " + err.Error()})
		return
	}
	if err := os.MkdirAll(pocsDir, 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "清空失败: " + err.Error()})
		return
	}
	sources := r.loadKBSources()
	for i := range sources {
		sources[i].LastSyncAt = ""
		sources[i].LastResult = "（本地已清空，下次同步会全量拉取）"
	}
	_ = r.saveKBSources(sources)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"cleared":       before.Total,
		"before_total":  before.Total,
		"pocs_removed":  len(entries),
		"sources_reset": len(sources),
	})
}

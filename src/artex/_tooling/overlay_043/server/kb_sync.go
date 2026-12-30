// Reconstructed multi-source knowledge-base sync for ARTEX 0.4.8.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Autumn-27/artex/kb"
)

func (r *Server) loadKBSources() []kbsource {
	if r.m == nil || r.m.pg == nil {
		return []kbsource{}
	}
	raw, ok, err := r.m.pg.GetSetting("kb_sources")
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return []kbsource{}
	}
	var out []kbsource
	if json.Unmarshal([]byte(raw), &out) != nil || out == nil {
		return []kbsource{}
	}
	return out
}

func (r *Server) saveKBSources(srcs []kbsource) error {
	if r.m == nil || r.m.pg == nil {
		return fmt.Errorf("数据库未连接")
	}
	blob, err := json.Marshal(srcs)
	if err != nil {
		return err
	}
	return r.m.pg.SetSetting("kb_sources", string(blob))
}

// kbSaveSources handles POST /api/kb/sources.
func (r *Server) kbSaveSources(w http.ResponseWriter, req *http.Request) {
	var payload struct {
		Sources []kbsource `json:"sources"`
	}
	if err := decode(req, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体不是合法 JSON: " + err.Error()})
		return
	}
	seen := map[string]bool{}
	var self []string
	for i := range payload.Sources {
		s := &payload.Sources[i]
		s.ID = strings.TrimSpace(s.ID)
		s.Name = strings.TrimSpace(s.Name)
		s.URL = strings.TrimSpace(s.URL)
		s.Token = strings.TrimSpace(s.Token)
		if s.ID == "" {
			s.ID = fmt.Sprintf("src-%d", rand.Int63n(1_000_000_000))
		}
		if seen[s.ID] {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("知识源 id 重复: %s", s.ID)})
			return
		}
		seen[s.ID] = true
		if s.Name == "" {
			s.Name = fmt.Sprintf("知识源 %d", i+1)
		}
		if s.URL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("第 %d 个知识源缺少地址", i+1)})
			return
		}
		if !strings.HasPrefix(s.URL, "http://") && !strings.HasPrefix(s.URL, "https://") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("第 %d 个知识源地址必须以 http:// 或 https:// 开头", i+1)})
			return
		}
		if isSelfKBUrl(s.URL) {
			self = append(self, s.ID)
		}
	}
	if err := r.saveKBSources(payload.Sources); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存失败: " + err.Error()})
		return
	}
	resp := map[string]any{"ok": true, "count": len(payload.Sources)}
	if len(self) > 0 {
		resp["self_sources"] = self
		resp["warning"] = fmt.Sprintf("注意：%s 填的是本机地址。保存没问题，可以验证 token 链路，但同步自己不会有新增（条目全已存在，只会走一遍内容更新）。真要拉数据请填对方的地址。", strings.Join(self, "、"))
	}
	writeJSON(w, http.StatusOK, resp)
}

// kbSync handles POST /api/kb/sync.
func (r *Server) kbSync(w http.ResponseWriter, req *http.Request) {
	if r.kb == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "知识库未启用"})
		return
	}
	sources := r.loadKBSources()
	if len(sources) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": []any{}, "message": "还没有配置知识源"})
		return
	}
	// The UI posts {"ids":[...],"full":false}; older callers used "sources".
	var payload struct {
		IDs     []string `json:"ids"`
		Sources []string `json:"sources"`
		Full    bool     `json:"full"`
	}
	_ = decode(req, &payload)
	filter := map[string]bool{}
	for _, id := range append(append([]string{}, payload.IDs...), payload.Sources...) {
		id = strings.TrimSpace(id)
		if id != "" {
			filter[id] = true
		}
	}
	ctx := req.Context()
	var results []kbSyncSourceResult
	var created, updated, skipped, failed int
	for i := range sources {
		src := &sources[i]
		if !src.Enabled {
			continue
		}
		if len(filter) > 0 && !filter[src.ID] {
			continue
		}
		res := r.syncOneKBSource(ctx, *src, payload.Full)
		results = append(results, res)
		created += res.Created
		updated += res.Updated
		skipped += res.Skipped
		failed += res.Failed
		now := time.Now().Format(time.RFC3339)
		src.LastSyncAt = now
		if res.NextSince != "" {
			src.LastSyncAt = res.NextSince
		}
		if res.OK {
			src.LastResult = fmt.Sprintf("新增 %d · 更新 %d · 跳过 %d · 失败 %d", res.Created, res.Updated, res.Skipped, res.Failed)
		} else {
			src.LastResult = "失败: " + res.Error
		}
	}
	if err := r.saveKBSources(sources); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"results": results,
		"message": fmt.Sprintf("新增 %d · 更新 %d · 跳过 %d · 失败 %d", created, updated, skipped, failed),
		"total":   len(results),
	})
}

const kbSyncMaxBytes = 64 << 20

func (r *Server) syncOneKBSource(ctx context.Context, src kbsource, full bool) kbSyncSourceResult {
	res := kbSyncSourceResult{ID: src.ID, Name: src.Name}
	client := r.kb
	if client == nil {
		res.Error = "知识库未启用"
		return res
	}
	base := strings.TrimRight(src.URL, "/")
	endpoint := base + "/api/kb/export?download=0&content=1"
	if !full && strings.TrimSpace(src.LastSyncAt) != "" {
		endpoint += "&since=" + url.QueryEscape(strings.TrimSpace(src.LastSyncAt))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.Error = "构造请求失败: " + err.Error()
		return res
	}
	if src.Token != "" {
		req.Header.Set("Authorization", "Bearer "+src.Token)
	}
	httpClient := &http.Client{Timeout: 120 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		res.Error = "连接失败: " + err.Error()
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, kbSyncMaxBytes+1))
	if err != nil {
		res.Error = "读取响应失败: " + err.Error()
		return res
	}
	if len(body) > kbSyncMaxBytes {
		res.Error = fmt.Sprintf("对端响应超过 %d MB 上限", kbSyncMaxBytes>>20)
		return res
	}
	if resp.StatusCode != http.StatusOK {
		res.Error = fmt.Sprintf("对端返回 HTTP %d: %s", resp.StatusCode, truncateStr(strings.TrimSpace(string(body)), 300))
		return res
	}
	var bundle kb.ExportBundle
	if err := json.Unmarshal(body, &bundle); err != nil {
		res.Error = "响应不是知识库导出格式（检查 Token 是否有效）: " + err.Error()
		return res
	}
	if bundle.Schema != "artex-kb-export" {
		res.Error = "响应不是知识库导出格式（检查 Token 是否有效）"
		return res
	}
	res.SelfTarget = isSelfKBUrl(src.URL)
	imported, err := client.Import(&bundle, kb.ImportOptions{Overwrite: true, ProtectLocal: true})
	if err != nil {
		res.Error = "合并失败: " + err.Error()
		return res
	}
	res.Fetched = imported.Total
	res.Created = imported.Created
	res.Updated = imported.Updated
	res.Skipped = imported.Skipped
	res.Failed = imported.Failed
	res.Errors = imported.Errors
	res.NextSince = bundle.ExportedAt
	res.OK = true
	return res
}

func maskToken(tok string) string {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return ""
	}
	if len(tok) < 13 {
		return "****"
	}
	return tok[:4] + "********" + tok[len(tok)-4:]
}

func isSelfKBUrl(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "::1", "0.0.0.0", "127.0.0.1", "localhost":
		return true
	}
	return false
}

// kbListSources handles GET /api/kb/sources (tokens masked).
func (r *Server) kbListSources(w http.ResponseWriter, _ *http.Request) {
	sources := r.loadKBSources()
	for i := range sources {
		if strings.TrimSpace(sources[i].Token) != "" {
			sources[i].Token = maskToken(sources[i].Token)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources})
}

// Knowledge-base share tokens (0.4.8): issue/revoke/validate scoped tokens for
// cross-instance KB sync.
package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (r *Server) loadKBShareTokens() []kbShareToken {
	if r.m == nil || r.m.pg == nil {
		return nil
	}
	raw, ok, err := r.m.pg.GetSetting("kb_share_tokens")
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []kbShareToken
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

func (r *Server) saveKBShareTokens(tokens []kbShareToken) error {
	if r.m == nil || r.m.pg == nil {
		return fmt.Errorf("数据库未连接")
	}
	blob, err := json.Marshal(tokens)
	if err != nil {
		return err
	}
	return r.m.pg.SetSetting("kb_share_tokens", string(blob))
}

func hashKBShareToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// kbShareTokenList handles GET /api/kb/share-tokens.
func (r *Server) kbShareTokenList(w http.ResponseWriter, _ *http.Request) {
	tokens := r.loadKBShareTokens()
	out := make([]map[string]any, 0, len(tokens))
	for _, t := range tokens {
		m := map[string]any{
			"id":         t.ID,
			"name":       t.Name,
			"created_at": t.CreatedAt,
			"revoked":    t.Revoked,
		}
		if t.ExpiresAt != "" {
			m["expires_at"] = t.ExpiresAt
		}
		if t.LastUsedAt != "" {
			m["last_used_at"] = t.LastUsedAt
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": out})
}

// kbShareTokenCreate handles POST /api/kb/share-tokens.
func (r *Server) kbShareTokenCreate(w http.ResponseWriter, req *http.Request) {
	var payload struct {
		Name       string `json:"name"`
		TTLMinutes int    `json:"ttl_minutes"`
		TTLDays    int    `json:"ttl_days"`
	}
	if err := decode(req, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "参数解析失败: " + err.Error()})
		return
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "生成随机数失败: " + err.Error()})
		return
	}
	token := "kbshare_" + base64.RawURLEncoding.EncodeToString(buf)
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		name = "分享给 " + time.Now().Format("01-02 15:04")
	}
	ttl := time.Hour
	switch {
	case payload.TTLMinutes > 0:
		ttl = time.Duration(payload.TTLMinutes) * time.Minute
	case payload.TTLDays > 0:
		ttl = time.Duration(payload.TTLDays) * 24 * time.Hour
	}
	now := time.Now()
	t := kbShareToken{
		ID:        now.Format("20060102150405"),
		Name:      name,
		Hash:      hashKBShareToken(token),
		CreatedAt: now.Format(time.RFC3339),
		ExpiresAt: now.Add(ttl).Format(time.RFC3339),
	}
	tokens := r.loadKBShareTokens()
	// Guarantee a unique id even if two tokens are created in the same second.
	for _, old := range tokens {
		if old.ID == t.ID {
			t.ID = now.Format("20060102150405") + fmt.Sprintf("-%d", now.Nanosecond()%1000)
			break
		}
	}
	tokens = append(tokens, t)
	if err := r.saveKBShareTokens(tokens); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"id":         t.ID,
		"name":       t.Name,
		"token":      token,
		"created_at": t.CreatedAt,
		"expires_at": t.ExpiresAt,
		"export_url": "/api/kb/export?download=0&content=1",
		"hint":       "把这条 token 给对方，让他在「知识源」里填本机地址 + 这个 token",
	})
}

// kbShareTokenRevoke handles POST /api/kb/share-tokens/{id}/revoke.
func (r *Server) kbShareTokenRevoke(w http.ResponseWriter, req *http.Request) {
	id := strings.TrimSpace(req.PathValue("id"))
	tokens := r.loadKBShareTokens()
	found := false
	for i := range tokens {
		if tokens[i].ID == id {
			tokens[i].Revoked = true
			found = true
			break
		}
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "找不到这条 token"})
		return
	}
	if err := r.saveKBShareTokens(tokens); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// kbShareTokenDelete handles DELETE /api/kb/share-tokens/{id}.
func (r *Server) kbShareTokenDelete(w http.ResponseWriter, req *http.Request) {
	id := strings.TrimSpace(req.PathValue("id"))
	tokens := r.loadKBShareTokens()
	out := tokens[:0]
	found := false
	for _, t := range tokens {
		if t.ID == id {
			found = true
			continue
		}
		out = append(out, t)
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "找不到这条 token"})
		return
	}
	if err := r.saveKBShareTokens(out); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// matchKBShareToken validates a plaintext token and updates its last-used day.
func (r *Server) matchKBShareToken(token string) bool {
	token = strings.TrimSpace(token)
	if len(token) < 8 || !strings.HasPrefix(token, "kbshare_") {
		return false
	}
	hash := hashKBShareToken(token)
	tokens := r.loadKBShareTokens()
	now := time.Now()
	for i := range tokens {
		t := &tokens[i]
		if t.Revoked || t.Hash != hash {
			continue
		}
		if strings.TrimSpace(t.ExpiresAt) != "" {
			if exp, err := time.Parse(time.RFC3339, t.ExpiresAt); err == nil && now.After(exp) {
				continue
			}
		}
		if strings.TrimSpace(t.LastUsedAt) == "" || !sameDay(t.LastUsedAt, now) {
			t.LastUsedAt = now.Format(time.RFC3339)
			_ = r.saveKBShareTokens(tokens)
		}
		return true
	}
	return false
}

func sameDay(ts string, now time.Time) bool {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return false
	}
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

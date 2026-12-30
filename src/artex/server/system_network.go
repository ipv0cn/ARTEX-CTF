// RECOVERED IMPLEMENTATION for ARTEX 0.4.8 (D1 domain).
// LAN access toggle and process restart endpoints.
package server

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Autumn-27/artex/config"
)

// v2a1AllowLAN reads allow_lan from config.json without requiring the 0.4.8
// field on config.Config (the 0.4.3 struct predates it).
func v2a1AllowLAN() bool {
	raw := map[string]any{}
	if b, err := os.ReadFile(config.Path()); err == nil && len(b) > 0 {
		_ = json.Unmarshal(b, &raw)
	}
	v, _ := raw["allow_lan"].(bool)
	return v
}

// saveAllowLAN updates allow_lan in the on-disk config without disturbing the
// other fields.
func saveAllowLAN(allow bool) error {
	path := config.Path()
	raw := map[string]any{}
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		_ = json.Unmarshal(b, &raw)
	}
	raw["allow_lan"] = allow
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o600)
}

// GET /api/system/network
func (r *Server) systemNetworkGet(w http.ResponseWriter, _ *http.Request) {
	allow := v2a1AllowLAN()
	addr := strings.TrimSpace(r.listenAddr)
	if addr == "" {
		addr = "127.0.0.1:8787"
	}
	// needs_restart 比较的是「保存的开关」与「当前实际绑定形态」，而不是
	// 本次请求前后的值：allow_lan=true 时如果进程还绑在回环地址上，就需要
	// 重启才能对外提供服务；再把它关回去则与当前绑定重新一致，不再是待重启。
	loopback := isLoopbackListen(addr)
	writeJSON(w, http.StatusOK, systemNetworkState{
		AllowLAN:     allow,
		ListenAddr:   addr,
		LoopbackOnly: loopback,
		NeedsRestart: allow != !loopback,
		LocalURLs:    localURLs(allow, addr),
	})
}

// POST /api/system/network  body: {"allow_lan": bool}
func (r *Server) systemNetworkSet(w http.ResponseWriter, req *http.Request) {
	// 0.4.8 accepts an object with an optional allow_lan. An empty object (or an
	// absent field) is a no-op that still returns the current state.
	var body struct {
		AllowLAN *bool `json:"allow_lan"`
	}
	if err := decode(req, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	old := v2a1AllowLAN()
	allow := old
	if body.AllowLAN != nil {
		allow = *body.AllowLAN
		if err := config.SaveAllowLAN(allow); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "写入 config.json 失败: " + err.Error()})
			return
		}
		log.Printf("[system] 局域网访问开关已设为 %v（需重启生效）", allow)
	}
	addr := strings.TrimSpace(r.listenAddr)
	if addr == "" {
		addr = "127.0.0.1:8787"
	}
	loopback := isLoopbackListen(addr)
	writeJSON(w, http.StatusOK, systemNetworkState{
		AllowLAN:     allow,
		ListenAddr:   addr,
		LoopbackOnly: loopback,
		NeedsRestart: allow != !loopback,
		LocalURLs:    localURLs(allow, addr),
	})
}

// POST /api/system/restart
func (r *Server) systemRestart(w http.ResponseWriter, req *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restarting": true})
	go func() {
		time.Sleep(300 * time.Millisecond)
		os.Exit(75)
	}()
}

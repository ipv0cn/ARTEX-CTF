// Behavioral reconstruction of ARTEX 0.4.8 server/license.go.
// Recovered from the stripped binary: this is the commercial-licence gate.
// A release build has releaseBypass == "0". Changing it to "1" (test build, or
// a one-byte patch of the baked-in string) makes every gate pass.
package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/artex/licensing"
)

// releaseBypass is the compile-time/licence switch. "1" = skip all checks.
var releaseBypass = "0"

// Paths served even while the installation is not activated (login, setup,
// health, version, update and the licence endpoints themselves).
var licenseExempt = []string{
	"/api/auth/",
	"/api/license/",
	"/api/health",
	"/api/version",
	"/api/guest/",
	"/api/update/",
	"/api/setup/",
}

var (
	licenseCacheMu sync.Mutex
	licenseCached  bool
	licenseCacheAt time.Time
)

const licenseCacheTTL = 2 * time.Second

// LicenseState performs the full activation check and returns the machine code,
// the MAC-derived id and the reason when it is inactive.
func (m *Manager) LicenseState() LicenseState {
	st := LicenseState{}
	st.Machine = licensing.DeviceID()
	st.MAC = licensing.MACID()
	// A test build (releaseBypass=="1") reports an active local licence so the
	// UI does not open the activation dialog.
	if releaseBypass == "1" {
		st.Active = true
		st.Client = "本地测试"
		st.Expires = "永久"
		return st
	}

	if licensing.DebuggerPresent() || licensing.IntegrityViolated() {
		licensing.NoteAnomaly()
	}
	if licensing.HostileToolPresent() {
		licensing.NoteAnomaly()
	}
	if licensing.AnomalyTripped() {
		st.Reason = "运行环境不受支持"
		return st
	}

	code, ok, err := m.pg.GetSetting("license.code")
	if err != nil {
		st.Reason = "读取授权配置失败"
		return st
	}
	code = strings.TrimSpace(code)
	if !ok || code == "" {
		st.Reason = "尚未激活"
		return st
	}
	claims, err := licensing.Verify(code)
	if err != nil {
		st.Reason = err.Error()
		return st
	}
	if claims.Machine != "" && st.Machine == "" {
		st.Reason = "无法识别本机设备标识"
		return st
	}
	if !claims.MatchesDevice(st.Machine) {
		st.Reason = "授权码不属于这台设备"
		return st
	}
	if claims.MAC != "" && !claims.MatchesMAC(st.MAC) {
		st.Reason = "授权码绑定的网卡与本机不符"
		return st
	}
	st.Active = true
	st.Client = claims.Client
	st.Expires = claims.ExpiresText()
	st.BoundIDs = licensing.NormalizeIDs(claims.Machine + "," + claims.MAC)
	st.Devices = len(st.BoundIDs)
	licensing.ResetAnomaly()
	return st
}

// requireLicense is the handler-level helper: nil means "may proceed".
func (m *Manager) requireLicense() error {
	if releaseBypass == "1" {
		return nil
	}
	st := m.LicenseState()
	if st.Active {
		return nil
	}
	if st.Reason != "" {
		return errors.New(st.Reason)
	}
	return errors.New("需要激活：请先输入授权码")
}

// requireLicense (Server) wraps a handler with the 403 gate used on /api.
func (s *Server) requireLicense(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		for _, prefix := range licenseExempt {
			if strings.HasPrefix(p, prefix) {
				next.ServeHTTP(w, r)
				return
			}
		}
		if s.m.licenseActive() {
			next.ServeHTTP(w, r)
			return
		}
		writeErr(w, http.StatusForbidden, "需要激活：请先输入授权码")
	})
}

// licenseActive is the cached boolean form used by the middleware.
func (m *Manager) licenseActive() bool {
	if releaseBypass == "1" {
		return true
	}
	licenseCacheMu.Lock()
	defer licenseCacheMu.Unlock()
	if !licenseCacheAt.IsZero() && time.Since(licenseCacheAt) < licenseCacheTTL {
		return licenseCached
	}
	st := m.LicenseState()
	licenseCached = st.Active
	licenseCacheAt = time.Now()
	return licenseCached
}

func resetLicenseCache() {
	licenseCacheMu.Lock()
	licenseCached = false
	licenseCacheAt = time.Time{}
	licenseCacheMu.Unlock()
}

// GET /api/license/status
func (s *Server) licenseStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.m.LicenseState())
}

// POST /api/license/activate  {"code": "ARTEX-..."}
func (s *Server) licenseActivate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		writeErr(w, http.StatusBadRequest, "授权码不能为空")
		return
	}
	claims, err := licensing.Verify(code)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	deviceID := licensing.DeviceID()
	if claims.Machine != "" && deviceID == "" {
		writeErr(w, http.StatusBadRequest, "无法识别本机设备标识，请联系卖家")
		return
	}
	if !claims.MatchesDevice(deviceID) {
		// 0.4.8 原文拼接本机机器码："这个授权码不属于本机（本机机器码 <id>）"。
		writeErr(w, http.StatusBadRequest, "这个授权码不属于本机（本机机器码 "+deviceID+"）")
		return
	}
	if claims.MAC != "" && !claims.MatchesMAC(licensing.MACID()) {
		writeErr(w, http.StatusBadRequest, "这个授权码绑定的网卡与本机不符")
		return
	}
	if err := s.m.pg.SetSetting("license.code", code); err != nil {
		// 0.4.8 原文拼接底层错误："保存授权码失败：" + err.Error()。
		writeErr(w, http.StatusInternalServerError, "保存授权码失败："+err.Error())
		return
	}
	resetLicenseCache()
	writeJSON(w, http.StatusOK, s.m.LicenseState())
}

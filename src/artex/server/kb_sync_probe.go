// POST /api/kb/test-source — probe a remote ARTEX knowledge source.
package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func (r *Server) kbProbeSource(w http.ResponseWriter, req *http.Request) {
	var payload struct {
		URL      string `json:"url"`
		Token    string `json:"token"`
		Insecure bool   `json:"insecure"`
	}
	if err := decode(req, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok": false, "stage": "format", "error": "请求体不是合法 JSON: " + err.Error(),
		})
		return
	}
	base := strings.TrimSpace(payload.URL)
	if base == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "stage": "format", "error": "缺少地址"})
		return
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok": false, "stage": "format", "error": "地址要以 http:// 或 https:// 开头",
			"hint": "地址要以 http:// 或 https:// 开头",
		})
		return
	}
	endpoint := strings.TrimRight(base, "/") + "/api/kb/export?download=0&content=0"
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": false, "stage": "connect", "error": "构造请求失败: " + err.Error(), "probe": endpoint,
		})
		return
	}
	if strings.TrimSpace(payload.Token) != "" {
		httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(payload.Token))
	}
	client := &http.Client{Timeout: 20 * time.Second}
	if payload.Insecure {
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	}
	start := time.Now()
	resp, err := client.Do(httpReq)
	elapsed := time.Since(start).Milliseconds()
	reply := func(stage, code, msg, hint string, extra map[string]any) {
		m := map[string]any{
			"ok": false, "stage": stage, "error": msg, "hint": hint,
			"probe": endpoint, "elapsed_ms": elapsed,
		}
		for k, v := range extra {
			m[k] = v
		}
		if code != "" {
			m["status"] = code
		}
		writeJSON(w, http.StatusOK, m)
	}
	if err != nil {
		stage, hint := "connect", "端口没开或对端没在跑。确认对方 ARTEX 已启动，监听地址是 0.0.0.0 而不是只有 127.0.0.1"
		low := strings.ToLower(err.Error())
		switch {
		case strings.Contains(low, "timeout"), strings.Contains(low, "deadline"):
			hint = "超时。网络不通、被防火墙挡住，或者对方在 NAT 后面没有端口映射"
		case strings.Contains(low, "no such host"), strings.Contains(low, "server misbehaving"), strings.Contains(low, "lookup"):
			hint = "域名解析不了。确认拼写正确、DNS 能查到，或者在你这台机器上 ping 一下这个域名"
		case strings.Contains(low, "certificate"), strings.Contains(low, "x509"):
			hint = "证书校验失败。对端是 https 且用自签证书时，把「允许自签证书」打开"
		}
		reply(stage, "", err.Error(), hint, nil)
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, kbSyncMaxBytes+1))
	if err != nil {
		reply("read", "", "读取响应失败: "+err.Error(), "对端提前断开或网络中断，稍后重试", nil)
		return
	}
	if len(body) > kbSyncMaxBytes {
		reply("size", "", fmt.Sprintf("对端响应超过 %d MB 上限", kbSyncMaxBytes>>20), "知识库条目过多，先在对方导出后手动恢复；或缩小对端知识库", nil)
		return
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		reply("auth", fmt.Sprint(resp.StatusCode), fmt.Sprintf("对端返回 HTTP %d", resp.StatusCode),
			"Token 不对或没有权限。检查知识源里填的 token 是否与对端生成的一致", nil)
		return
	case resp.StatusCode == http.StatusNotFound:
		reply("route", fmt.Sprint(resp.StatusCode), "对端返回 404",
			"地址对了但没有 /api/kb/export 这个路径 —— 如果前面有 nginx，确认它转发了 /api；或者对端 ARTEX 版本太老没有知识库功能", nil)
		return
	case resp.StatusCode != http.StatusOK:
		reply("http", fmt.Sprint(resp.StatusCode), fmt.Sprintf("对端返回 HTTP %d: %s", resp.StatusCode, truncateStr(strings.TrimSpace(string(body)), 300)),
			"对端返回了非 200 状态。检查对端服务状态与反向代理配置", nil)
		return
	}
	var bundle struct {
		Schema  string `json:"schema"`
		Version int    `json:"version"`
		Count   int    `json:"count"`
		Entries []any  `json:"entries"`
	}
	if err := json.Unmarshal(body, &bundle); err != nil {
		reply("format", "", "返回的不是 JSON: "+err.Error(),
			"多半是反向代理把 /api 也指到了前端页面。确认 nginx 里 location /api/ 转发到了 ARTEX 的 8787 端口", nil)
		return
	}
	if bundle.Schema != "artex-kb-export" {
		reply("format", "", fmt.Sprintf("返回的 JSON 不是知识库导出格式（schema=%q）", bundle.Schema),
			"确认这个地址指向的是一台 ARTEX，且版本支持知识库同步", nil)
		return
	}
	self := isSelfKBUrl(base)
	hint := "链路是通的（token 与导出都正常）。"
	if self {
		hint = "链路是通的（token 与导出都正常）。但这个地址指向本机 —— 同步自己不会有新增条目，只会把同样的内容重新写一遍。要真的拉数据，请填对方的 IP 或域名。"
	}
	count := bundle.Count
	if count == 0 {
		count = len(bundle.Entries)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"stage":       "done",
		"count":       count,
		"schema":      bundle.Schema,
		"self_target": self,
		"hint":        hint,
		"probe":       endpoint,
		"elapsed_ms":  elapsed,
	})
}

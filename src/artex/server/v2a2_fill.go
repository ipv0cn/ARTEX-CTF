// V2A2: helpers from the 0.4.8 server delta that are not present in the 0.4.3
// authoritative source. Recovered from _reverse/decomp + _reverse/asm.
package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// isFakeIP reports whether ip is in the 198.18.0.0/15 benchmarking range that
// mihomo's fake-ip DNS hands out. Recovered from isFakeIP (0x1179ce0): only the
// IPv4 form is inspected and the first octet must be 198, the second 18 or 19.
func isFakeIP(ip string) bool {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return false
	}
	v4 := parsed.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)
}

// isLoopbackListen reports whether a listen address binds only loopback.
// Recovered from isLoopbackListen (0x11fb8a0): SplitHostPort + EqualFold with
// "localhost" + net.IP.IsLoopback.
func isLoopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		host = strings.TrimSpace(addr)
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// localURLs builds the URLs shown on the settings page. Recovered from
// localURLs (0x11fb9a0): loopback is always listed; when listening on all
// interfaces (or allowLAN) every non-loopback IPv4 interface address is added.
func localURLs(allowLAN bool, addr string) []string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		host = strings.TrimSpace(addr)
		port = "8787"
	}
	host = strings.Trim(host, "[]")
	urls := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(h string) {
		if h == "" {
			return
		}
		u := "http://" + net.JoinHostPort(h, port)
		if !seen[u] {
			seen[u] = true
			urls = append(urls, u)
		}
	}
	listenAll := host == "" || host == "0.0.0.0" || host == "::"
	if !listenAll && !isLoopbackListen(addr) {
		add(host)
		return urls
	}
	add("127.0.0.1")
	if !allowLAN && !listenAll {
		return urls
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return urls
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				add(v4.String())
			}
		}
	}
	return urls
}

// normalizeAccount strips sticky-session parameters and the "-region-XX"
// suffix from a residential-proxy account. Recovered from normalizeAccount
// (0x1178880): TrimSpace -> stripSessionParams -> ToLower -> Index("-region-")
// -> Trim(..., "-") on either the prefix or the whole account.
func normalizeAccount(account string) string {
	account = strings.TrimSpace(account)
	if account == "" {
		return ""
	}
	account = stripSessionParams(account)
	lower := strings.ToLower(account)
	if idx := strings.Index(lower, "-region-"); idx > 0 {
		return strings.Trim(account[:idx], "-")
	}
	return strings.Trim(account, "-")
}

// resolveViaDoH resolves a hostname to an IPv4 address, preferring the system
// resolver and falling back to the two DoH endpoints baked into the binary
// (1.1.1.1 and dns.google). Fake-IP answers are skipped. Recovered from
// resolveViaDoH (0x1179720).
func resolveViaDoH(host string) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return "", fmt.Errorf("主机名为空")
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String(), nil
	}
	if ips, err := net.LookupHost(host); err == nil {
		for _, s := range ips {
			ip := net.ParseIP(s)
			if ip == nil {
				continue
			}
			if v4 := ip.To4(); v4 != nil && !isFakeIP(v4.String()) {
				return v4.String(), nil
			}
		}
	}
	for _, u := range []string{
		"https://1.1.1.1/dns-query?name=" + host + "&type=A",
		"https://dns.google/resolve?name=" + host + "&type=A",
	} {
		req, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/dns-json")
		client := &http.Client{Timeout: 8 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		var out struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		err = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		if err != nil {
			continue
		}
		for _, a := range out.Answer {
			if a.Type != 1 {
				continue
			}
			ip := net.ParseIP(a.Data)
			if ip == nil {
				continue
			}
			if v4 := ip.To4(); v4 != nil && !isFakeIP(v4.String()) {
				return v4.String(), nil
			}
		}
	}
	return "", fmt.Errorf("DoH 未解析出 IPv4 地址: %s", host)
}

// poolErrError renders a proxy-pool error while masking URL userinfo.
func poolErrError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if idx := strings.Index(msg, "://"); idx >= 0 {
		if at := strings.Index(msg[idx:], "@"); at >= 0 {
			msg = msg[:idx+3] + "***" + msg[idx+at:]
		}
	}
	return msg
}

// pySitterMax is the maximum number of python processes the sitter may keep,
// read from ARTEX_PY_MAX. Recovered from pySitterMax (0x1183220).
func pySitterMax() int {
	v := strings.TrimSpace(os.Getenv("ARTEX_PY_MAX"))
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

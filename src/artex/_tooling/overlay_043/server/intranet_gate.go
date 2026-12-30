// R3: intranet address classification (intranet_gate.go).
package server

import (
	"net"
	"strings"
)

// ClassifyIntranet returns 1 when raw resolves to a private/loopback/link-local
// unicast address, else 0. Accepts bare IPs, "host:port" and "[v6]:port".
func ClassifyIntranet(raw string) int {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	host := s
	if strings.HasPrefix(s, "[") {
		if i := strings.Index(s, "]"); i > 1 {
			host = s[1:i]
		}
	} else if h, _, err := net.SplitHostPort(s); err == nil {
		host = h
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return 0
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return 1
	}
	return 0
}

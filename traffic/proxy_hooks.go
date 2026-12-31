package traffic

import (
	"context"
	"net"
	"net/http"
	"strings"

	"github.com/Autumn-27/artex/egress"
	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

// Requestheaders runs for every request the proxy sees: the CONNECT that opens
// a tunnel, each request inside an intercepted tunnel, and each plain-HTTP
// request. The recording proxy takes no credentials, so a Proxy-Authorization
// header is only ever meant for it (clients send the proxy URL's userinfo
// there): it is dropped here, before anything is forwarded, and never reaches
// the target or the recording. A plain-HTTP request for another host than the
// client connection's upstream connection is sent on a connection of its own
// (otherUpstream).
func (s *sink) Requestheaders(f *mproxy.Flow) {
	if f.Request == nil || f.ConnContext == nil || f.ConnContext.ClientConn == nil {
		return
	}
	id := f.ConnContext.ClientConn.Id
	f.Request.Header.Del("Proxy-Authorization")
	if f.Request.Method == http.MethodConnect || f.Request.URL == nil {
		return
	}
	if s.t != nil {
		var r *upstreamRoute
		if route, ok := s.t.routes.Load(id); ok {
			r = route.(*upstreamRoute)
			if err := r.tlsVerificationError(); err != nil {
				// The recorder authenticated fingerprint TLS after its upstream
				// handshake. Refuse before forwarding any HTTP bytes; the caller's
				// synchronized error slot restores err instead of storing this 502.
				f.Response = &mproxy.Response{StatusCode: http.StatusBadGateway, Header: make(http.Header)}
				return
			}
		}
		if r != nil && !r.bypassRewrites && r.taskID != "" && r.bashCallToken != "" {
			if g := s.t.bashLoopGuardIfSet(); g != nil {
				if resp := g.PreemptResponse(r.taskID, r.bashCallToken, f.Request.Method, f.Request.URL); resp != nil {
					f.Response = resp
					return
				}
			}
		}
		s.t.rememberFingerprintFlow(f)
		s.t.rememberFlowTask(f)
	}
	if otherUpstream(f) || hostOverride(f.Request.Raw()) != "" {
		// The separate client sends the absolute URL to the leg of the
		// connection, whose credentials carry a Host of its own (legFor).
		f.UseSeparateClient = true
	}
	if s.t != nil {
		s.t.holdForTarget(f)
		s.t.rememberFlowStart(f)
	}
}

// holdForTarget waits while the target of the request is in backoff. When the
// client leaves meanwhile, the proxy sends nothing: it uses the same context for
// the upstream request. A fingerprint request has a short deadline of its own
// and is not held.
func (t *Traffic) holdForTarget(f *mproxy.Flow) {
	if t.backoff == nil || t.bypassRewritesForFlow(f) {
		return
	}
	ctx := context.Background()
	if raw := f.Request.Raw(); raw != nil {
		ctx = raw.Context()
	}
	_ = t.backoff.Wait(ctx, egress.HostKey(f.Request.URL))
}

// otherUpstream reports whether a plain-HTTP request names another host:port
// than the upstream connection go-mitmproxy keeps for its client connection.
// go-mitmproxy (v1.9.2) dials that connection for the host of the first
// plain-HTTP request and sends every later request of the client connection
// over it, unless an addon rewrote the URL. A keep-alive client (Go, curl)
// shares one proxy connection across plain-HTTP hosts, so a request for host
// b, with b's Cookie and Authorization headers, was delivered to host a. Such
// a request takes go-mitmproxy's separate client instead, which dials the
// request's own host through the same upstream proxy setting. Requests inside
// an intercepted TLS tunnel are left alone: the tunnel names its server.
func otherUpstream(f *mproxy.Flow) bool {
	cc := f.ConnContext
	if cc.ServerConn == nil || cc.ClientConn.Tls || !strings.EqualFold(f.Request.URL.Scheme, "http") {
		return false
	}
	port := f.Request.URL.Port()
	if port == "" {
		port = "80"
	}
	return !strings.EqualFold(net.JoinHostPort(f.Request.URL.Hostname(), port), cc.ServerConn.Address)
}

// ClientConnected registers a new client connection, so its first request can
// decide its upstream route (capture.go).
func (s *sink) ClientConnected(c *mproxy.ClientConn) {
	if s.t != nil {
		s.t.connOpened(c)
	}
}

// ServerDisconnected notes an upstream connection that closed under a live
// fingerprint request (capture.go).
func (s *sink) ServerDisconnected(c *mproxy.ConnContext) {
	if s.t != nil {
		s.t.upstreamClosed(c)
	}
}

// ClientDisconnected forgets a closed connection's route, and asks for a sweep
// of the request snapshots its flows may have left (rewrite_flow.go).
func (s *sink) ClientDisconnected(c *mproxy.ClientConn) {
	if c != nil && s.t != nil {
		s.t.connClosed(c)
	}
	if s.t != nil {
		s.t.snaps.requestSweep()
	}
}

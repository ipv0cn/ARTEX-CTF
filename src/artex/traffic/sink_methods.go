package traffic

import (
	"io"
	"net/http"
	"time"

	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

// Request records the start time of every in-flight host so sweepSilent can
// ban hosts that stop answering entirely. Evidence: asm at 0xee4160 locks
// Traffic.silentMu and writes Traffic.silentPend[host] = time.Now().
func (s *sink) Request(f *mproxy.Flow) {
	if f == nil || f.Request == nil || f.Request.URL == nil {
		return
	}
	host := f.Request.URL.Hostname()
	if host == "" {
		return
	}
	t := s.t
	t.silentMu.Lock()
	if t.silentPend == nil {
		t.silentPend = make(map[string]time.Time)
	}
	t.silentPend[host] = time.Now()
	t.silentMu.Unlock()
}

// The remaining Addon hooks intentionally shadow mproxy.BaseAddon's no-ops.
// They are empty in the 0.4.8 binary (0xef9ce0..0xef9ee0); the stream modifiers
// return their input unchanged, which is what BaseAddon does too. Declaring
// them keeps the recovered pclntab symbol set complete and makes the sink's
// behavior explicit rather than dependent on embedding.

func (s *sink) ClientConnected(*mproxy.ClientConn)                   {}
func (s *sink) ClientDisconnected(*mproxy.ClientConn)                {}
func (s *sink) ServerConnected(*mproxy.ConnContext)                  {}
func (s *sink) ServerDisconnected(*mproxy.ConnContext)               {}
func (s *sink) TlsEstablishedServer(*mproxy.ConnContext)             {}
func (s *sink) Requestheaders(*mproxy.Flow)                          {}
func (s *sink) Responseheaders(*mproxy.Flow)                         {}
func (s *sink) AccessProxyServer(*http.Request, http.ResponseWriter) {}
func (s *sink) WebSocketStart(*mproxy.Flow)                          {}
func (s *sink) WebSocketMessage(*mproxy.Flow)                        {}
func (s *sink) WebSocketEnd(*mproxy.Flow)                            {}
func (s *sink) SSEStart(*mproxy.Flow)                                {}
func (s *sink) SSEMessage(*mproxy.Flow)                              {}
func (s *sink) SSEEnd(*mproxy.Flow)                                  {}
func (s *sink) HTTPConnectError(*mproxy.Flow, error)                 {}

func (s *sink) StreamRequestModifier(_ *mproxy.Flow, in io.Reader) io.Reader {
	return in
}

func (s *sink) StreamResponseModifier(_ *mproxy.Flow, in io.Reader) io.Reader {
	return in
}

var _ mproxy.Addon = (*sink)(nil)

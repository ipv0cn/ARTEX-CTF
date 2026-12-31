package traffic

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

// startProxy runs a real recording proxy on a free loopback port and returns it
// with its sink and URL. extra addons run after the recording sink.
func startProxy(t *testing.T, extra ...mproxy.Addon) (*Traffic, *sink, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	tr, err := Open(t.TempDir(), addr)
	if err != nil {
		_ = ln.Close()
		t.Fatal(err)
	}
	s := tr.proxy.Addons[0].(*sink)
	for _, a := range extra {
		tr.proxy.AddAddon(a)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- tr.proxy.Serve(ln) }()
	t.Cleanup(func() {
		if err := tr.Close(); err != nil {
			t.Errorf("close recording proxy: %v", err)
		}
		select {
		case err := <-stopped:
			if !errors.Is(err, http.ErrServerClosed) {
				t.Errorf("recording proxy exited unexpectedly: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("recording proxy on %s still running after Close", addr)
		}
	})
	return tr, s, "http://" + addr
}

// proxyClient is a curl-like client: it sends the proxy URL's userinfo as
// Proxy-Authorization on CONNECT and on plain-HTTP requests, and trusts the CA.
func proxyClient(t *testing.T, tr *Traffic, proxyURL string) *http.Client {
	t.Helper()
	pem, err := os.ReadFile(tr.CACertPath())
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("no CA in", tr.CACertPath())
	}
	u, _ := url.Parse(proxyURL)
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u), TLSClientConfig: &tls.Config{RootCAs: pool}}}
}

// probe records the ClientConn of each request the proxy sees, after the sink.
type probe struct {
	mproxy.BaseAddon
	mu   sync.Mutex
	conn map[string]string // "METHOD url" -> ClientConn.Id
}

func (p *probe) Requestheaders(f *mproxy.Flow) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn == nil {
		p.conn = map[string]string{}
	}
	p.conn[f.Request.Method+" "+f.Request.URL.String()] = f.ConnContext.ClientConn.Id.String()
}

func get(t *testing.T, c *http.Client, u string) {
	t.Helper()
	resp, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET %s: %d", u, resp.StatusCode)
	}
}

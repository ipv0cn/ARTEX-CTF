package traffic

import (
	"net/http"
	"strconv"

	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

// proxyRefusal answers a request that is not forwarded to the target.
func proxyRefusal(body string) *mproxy.Response {
	return &mproxy.Response{
		StatusCode: http.StatusTooManyRequests,
		Header: http.Header{
			"Content-Type":   []string{"text/plain; charset=utf-8"},
			"Content-Length": []string{strconv.Itoa(len(body))},
		},
		Body: []byte(body),
	}
}

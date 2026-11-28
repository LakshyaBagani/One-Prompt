// Package outbound builds the HTTP client used for every call to a social
// platform or AI provider.
package outbound

import (
	"net/http"
	"net/url"
	"strings"
	"time"
)

// NewClient returns a client with sane timeouts. When mockURL is set (dev
// and tests only; config refuses it in production) every request is sent to
// <mockURL>/<original-host><original-path> instead, so a local mock can
// stand in for LinkedIn, X, Threads, Instagram, Reddit and the AI APIs.
func NewClient(mockURL string, timeout time.Duration) *http.Client {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.MaxIdleConnsPerHost = 16
	var rt http.RoundTripper = base
	if mockURL != "" {
		rt = &rewriter{target: strings.TrimRight(mockURL, "/"), next: base}
	}
	return &http.Client{Timeout: timeout, Transport: rt}
}

type rewriter struct {
	target string
	next   http.RoundTripper
}

func (r *rewriter) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasPrefix(req.URL.String(), r.target) {
		return r.next.RoundTrip(req)
	}
	u, err := url.Parse(r.target + "/" + req.URL.Host + req.URL.EscapedPath())
	if err != nil {
		return nil, err
	}
	u.RawQuery = req.URL.RawQuery
	clone := req.Clone(req.Context())
	clone.URL = u
	clone.Host = u.Host
	return r.next.RoundTrip(clone)
}

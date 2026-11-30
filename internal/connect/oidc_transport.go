package connect

import (
	"io"
	"net/http"
	"sync"
)

// oidcTransport bounds discovery/JWKS/token bodies and concurrent provider
// requests. Tokens are never cached, logged, or retained by this transport.
type oidcTransport struct {
	base http.RoundTripper
	gate chan struct{}
}
type boundedOIDCBody struct {
	io.Reader
	body    io.ReadCloser
	release func()
	once    sync.Once
}

func (b *boundedOIDCBody) Close() error { e := b.body.Close(); b.once.Do(b.release); return e }
func (t oidcTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if e := acquire(r.Context(), t.gate); e != nil {
		return nil, e
	}
	response, e := t.base.RoundTrip(r)
	if e != nil {
		<-t.gate
		return nil, e
	}
	response.Body = &boundedOIDCBody{Reader: io.LimitReader(response.Body, 1<<20), body: response.Body, release: func() { <-t.gate }}
	return response, nil
}

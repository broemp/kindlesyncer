package connect

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"kindlesyncer/internal/amazon"
	"kindlesyncer/internal/config"
)

func TestOIDCFlowSessionBoundsAndExpiry(t *testing.T) {
	h, p, tenants := oidcFixture(t)
	now := time.Now()
	h.options.Clock = func() time.Time { return now }
	for i := 0; i < maxAuthEntries; i++ {
		id, e := randomToken()
		if e != nil {
			t.Fatal(e)
		}
		h.flows[id] = loginFlow{expires: now.Add(time.Hour)}
	}
	if w := oidcRequest(h, "GET", "/auth/oidc/login", "", nil, "", nil); w.Code != 429 || len(h.flows) != maxAuthEntries {
		t.Fatal("flow bound", w.Code)
	}
	h.flows = map[string]loginFlow{}
	for i := 0; i < maxAuthEntries; i++ {
		id, _ := randomToken()
		h.sessions[id] = oidcSession{tenant: h.guard, expires: now.Add(time.Hour)}
	}
	callback, flow := beginOIDC(t, h, p, nil)
	if w := oidcRequest(h, "GET", callback, "", []*http.Cookie{flow}, "", nil); w.Code != 503 || len(tenants) != 0 {
		t.Fatal("capacity provisioned a tenant", w.Code)
	}
	h.sessions = map[string]oidcSession{}
	cookie, _ := completeOIDC(t, h, p, nil)
	// Rotation consumes no additional slot and must still work at capacity.
	for len(h.sessions) < maxAuthEntries {
		id, _ := randomToken()
		h.sessions[id] = oidcSession{tenant: h.guard, expires: now.Add(sessionLife)}
	}
	old := cookie
	cookie, _ = completeOIDC(t, h, p, old)
	if len(h.sessions) != maxAuthEntries {
		t.Fatal("rotation changed session capacity")
	}
	if w := oidcRequest(h, "GET", "/api/books", "", []*http.Cookie{old}, "", nil); w.Code != 401 {
		t.Fatal("full-capacity rotation did not revoke old session")
	}
	tenant := tenants["alice"]
	tenant.mu.Lock()
	tenant.transactions["pending"] = registrationTransaction{sessionID: cookie.Value, expires: now.Add(24 * time.Hour)}
	tenant.mu.Unlock()
	now = now.Add(sessionLife + time.Second)
	if w := oidcRequest(h, "GET", "/api/books", "", []*http.Cookie{cookie}, "", nil); w.Code != 401 {
		t.Fatal("expired session", w.Code)
	}
	if len(h.sessions) != 0 || len(tenant.transactions) != 0 {
		t.Fatal("expiry did not revoke registration")
	}
}
func TestSharedProviderGateAcrossTenantManagers(t *testing.T) {
	gate := make(chan struct{}, 4)
	entered := make(chan struct{}, 8)
	release := make(chan struct{})
	var wg sync.WaitGroup
	readers := make([]*Manager, 8)
	for i := range readers {
		fake := &fakeAmazon{fetch: func(ctx context.Context) (*amazon.Progress, error) {
			entered <- struct{}{}
			select {
			case <-release:
				return &amazon.Progress{}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}}
		m, e := NewManager(testVault(t), config.Credentials{}, Factories{Amazon: func(config.Credentials) (AmazonReader, error) { return fake, nil }, Gate: gate})
		if e != nil {
			t.Fatal(e)
		}
		if e = m.SaveAmazon("offline-cookie", "offline-token"); e != nil {
			t.Fatal(e)
		}
		readers[i] = m
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, m := range readers {
		wg.Add(1)
		go func(m *Manager) { defer wg.Done(); m.ReadAmazon(ctx, "B000000000") }(m)
	}
	for i := 0; i < cap(gate); i++ {
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("provider gate did not fill")
		}
	}
	select {
	case <-entered:
		cancel()
		close(release)
		wg.Wait()
		t.Fatal("aggregate provider limit exceeded")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	wg.Wait()
	if len(gate) != 0 {
		t.Fatal("provider slots leaked")
	}
}

type oidcRoundTripFunc func(*http.Request) (*http.Response, error)

func (f oidcRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestOIDCTransportBoundsAndReleasesBodies(t *testing.T) {
	gate := make(chan struct{}, 1)
	transport := oidcTransport{gate: gate, base: oidcRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 2<<20)))}, nil
	})}
	req, _ := http.NewRequest("GET", "https://fixture.example/keys", nil)
	resp, e := transport.RoundTrip(req)
	if e != nil {
		t.Fatal(e)
	}
	b, e := io.ReadAll(resp.Body)
	if e != nil || len(b) != (1<<20) || len(gate) != 1 {
		t.Fatal("body bound", len(b), e)
	}
	resp.Body.Close()
	resp.Body.Close()
	if len(gate) != 0 {
		t.Fatal("slot leak")
	}
}

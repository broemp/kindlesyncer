package kosync

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadAndWriteWire(t *testing.T) {
	calls := 0
	c, err := New("https://example.test/base/#", "alice", "secret", "Bridge", "stable", fake(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("x-auth-user") != "alice" || r.Header.Get("x-auth-key") != "secret" || r.Header.Get("Accept") != "application/vnd.koreader.v1+json" {
			t.Error("missing auth or accept")
		}
		switch calls {
		case 1:
			if r.Method != "GET" || r.URL.String() != "https://example.test/base/syncs/progress/abc_123" {
				t.Errorf("read wire: %s %s", r.Method, r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"document":"abc_123","progress":"/body/x","percentage":0.5,"device":"reader","device_id":"id","timestamp":123.5}`))}, nil
		case 2:
			if r.Method != "PUT" || r.URL.String() != "https://example.test/base/syncs/progress" || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("write wire: %s %s", r.Method, r.URL)
			}
			var body map[string]any
			if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
				t.Fatal(e)
			}
			want := map[string]any{"document": "abc_123", "progress": "/body/x", "percentage": 0.5, "device": "Bridge", "device_id": "stable"}
			if !reflect.DeepEqual(body, want) {
				t.Errorf("payload: %#v", body)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"document":"abc_123","timestamp":124}`))}, nil
		}
		t.Fatal("unexpected request")
		return nil, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.ReadProgress(context.Background(), "abc_123")
	if err != nil || p == nil || p.Document != "abc_123" || p.Progress != "/body/x" || p.Percentage != .5 || p.Device == nil || *p.Device != "reader" || p.DeviceID == nil || *p.DeviceID != "id" || p.Timestamp == nil || *p.Timestamp != 123.5 {
		t.Fatalf("progress: %+v %v", p, err)
	}
	result, err := c.WriteProgress(context.Background(), "abc_123", "/body/x", .5)
	if err != nil || result == nil || result.Document != "abc_123" || result.Timestamp == nil || *result.Timestamp != 124 || result.Acknowledgement != "standard" || calls != 2 {
		t.Fatalf("write: %+v %v calls %d", result, err, calls)
	}
}

func TestTLSRedirectAndDefaultVerification(t *testing.T) {
	var targetCalls atomic.Int32
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetCalls.Add(1) }))
	defer target.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-auth-key") != "secret" {
			t.Error("missing source auth")
		}
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()
	c, err := New(source.URL, "alice", "secret", "d", "i", source.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Auth(context.Background()); !errors.Is(err, ErrProtocol) {
		t.Fatalf("redirect: %v", err)
	}
	if targetCalls.Load() != 0 {
		t.Fatal("redirect forwarded credentials")
	}
	c, err = New(source.URL, "alice", "secret", "d", "i", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Auth(context.Background()); !errors.Is(err, ErrTransient) {
		t.Fatalf("self-signed TLS: %v", err)
	}
}
func TestInFlightCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(started); <-r.Context().Done() }))
	defer server.Close()
	c, _ := New(server.URL, "alice", "secret", "d", "i", server.Client())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := c.Auth(ctx); done <- err }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrTransient) {
			t.Fatalf("cancellation: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("request did not cancel")
	}
}

type endlessBody struct{ n int }

func (b *endlessBody) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	b.n += len(p)
	return len(p), nil
}
func (b *endlessBody) Close() error { return nil }
func TestInjectedResponseBound(t *testing.T) {
	b := &endlessBody{}
	c, _ := New("https://example.test", "u", "k", "d", "i", fake(func(*http.Request) (*http.Response, error) { return &http.Response{StatusCode: 200, Body: b}, nil }))
	_, err := c.Auth(context.Background())
	if !errors.Is(err, ErrProtocol) || b.n != 1024*1024+1 {
		t.Fatalf("error %v read %d", err, b.n)
	}
}

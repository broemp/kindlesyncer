package app

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/config"
)

func TestContainerBindRejectedBeforeListenWithoutCompleteOptIn(t *testing.T) {
	for _, tc := range []struct {
		name, origin string
		allow        bool
	}{
		{"no-opt-in", "https://example.test", false},
		{"no-origin", "", true},
		{"not-https", "http://example.test", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{Database: filepath.Join(t.TempDir(), "state.sqlite"), Host: "0.0.0.0", Port: 18080, IntervalSeconds: 300, AllowContainerNetwork: tc.allow}
			called := false
			err := Run(context.Background(), cfg, config.Credentials{APIToken: "synthetic-token", PublicOrigin: tc.origin}, false, Dependencies{Listen: func(_, _ string) (net.Listener, error) { called = true; return nil, nil }})
			if err == nil || called {
				t.Fatal("unsafe container bind reached listener")
			}
		})
	}
}

func TestContainerBindWiringAndLoopbackHealth(t *testing.T) {
	cfg := config.Config{Database: filepath.Join(t.TempDir(), "state.sqlite"), Host: "0.0.0.0", Port: 18080, IntervalSeconds: 300, AllowContainerNetwork: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type listening struct {
		listener net.Listener
		address  string
	}
	ready := make(chan listening, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, cfg, config.Credentials{APIToken: "synthetic-token", PublicOrigin: "https://example.test"}, false, Dependencies{Listen: func(_, address string) (net.Listener, error) {
			// Never actually expose the test process on host wildcard/LAN.
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err == nil {
				ready <- listening{listener, address}
			}
			return listener, err
		}})
	}()
	var active listening
	select {
	case active = <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener timeout")
	}
	if active.address != "0.0.0.0:18080" {
		t.Fatal("container opt-in did not reach listener")
	}
	base := "http://" + active.listener.Addr().String()
	if !checkHealth(ctx, base+"/health") {
		t.Fatal("credential-free loopback health failed with container bind")
	}
	request, err := http.NewRequest("POST", base+"/api/login", strings.NewReader(`{"token":"synthetic-token"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "example.test"
	request.Header.Set("Origin", "https://example.test")
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 || len(response.Cookies()) != 1 || !response.Cookies()[0].Secure {
		t.Fatal("container bind changed HTTPS origin/session behavior")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown timeout")
	}
}

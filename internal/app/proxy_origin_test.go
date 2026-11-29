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

func TestInvalidPublicOriginFailsBeforeListen(t *testing.T) {
	cfg := config.Config{Database: filepath.Join(t.TempDir(), "state.sqlite"), Host: "127.0.0.1", Port: 8765, IntervalSeconds: 300}
	called := false
	err := Run(context.Background(), cfg, config.Credentials{APIToken: "token", PublicOrigin: "http://example.test"}, false, Dependencies{Listen: func(_, _ string) (net.Listener, error) { called = true; return nil, nil }})
	if err == nil || called {
		t.Fatalf("err=%v listen=%v", err, called)
	}
}

func TestPublicOriginWiring(t *testing.T) {
	cfg := config.Config{Database: filepath.Join(t.TempDir(), "state.sqlite"), Host: "127.0.0.1", Port: 8765, IntervalSeconds: 300, APITokenEnv: "TOKEN"}
	creds, err := cfg.Credentials(func(k string) (string, bool) {
		switch k {
		case "TOKEN":
			return "token", true
		case "KINDLESYNCER_PUBLIC_ORIGIN":
			return "https://example.test", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listeners := make(chan net.Listener, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, cfg, creds, false, Dependencies{Listen: func(_, _ string) (net.Listener, error) {
			l, e := net.Listen("tcp", "127.0.0.1:0")
			if e == nil {
				listeners <- l
			}
			return l, e
		}})
	}()
	var l net.Listener
	select {
	case l = <-listeners:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener timeout")
	}
	req, err := http.NewRequest("POST", "http://"+l.Addr().String()+"/api/login", strings.NewReader(`{"token":"token"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "example.test"
	req.Header.Set("Origin", "https://example.test")
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || len(resp.Cookies()) != 1 || !resp.Cookies()[0].Secure {
		t.Fatalf("response: %v %v", resp.Status, resp.Cookies())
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

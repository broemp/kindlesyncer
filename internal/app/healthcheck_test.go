package app

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/config"
)

func TestHealthcheckCLI(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   int
	}{
		{"success", 200, `{"ok":true}`, 0},
		{"false", 200, `{"ok":false}`, 1},
		{"invalid", 200, `not json`, 1},
		{"extra JSON", 200, `{"ok":true}{}`, 1},
		{"large", 200, `{"ok":true,"padding":"` + strings.Repeat("a", 4096) + `"}`, 1},
		{"status", 503, `{"ok":true}`, 1},
		{"redirect", 302, `{"ok":true}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/health" {
					t.Errorf("path %s", r.URL.Path)
				}
				w.Header().Set("Location", "/health")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer s.Close()
			var out, stderr bytes.Buffer
			deps := Dependencies{LoadConfig: func(string) (config.Config, error) { t.Fatal("loaded config"); return config.Config{}, nil }, LookupEnv: func(string) (string, bool) { t.Fatal("looked up credentials"); return "", false }}
			code := Execute(context.Background(), []string{"--healthcheck-url", s.URL + "/health"}, &out, &stderr, deps)
			if code != tc.want || (code != 0 && stderr.String() != "kindlesyncer: healthcheck failed\n") {
				t.Fatalf("code %d stderr %q", code, stderr.String())
			}
		})
	}
}

func TestHealthcheckURLSafety(t *testing.T) {
	for _, u := range []string{"", "https://127.0.0.1/health", "http://localhost/health", "http://192.168.1.1/health", "http://[::1]/health", "http://[::ffff:127.0.0.1]/health", "http://user:secret@127.0.0.1/health", "http://127.0.0.1/health?", "http://127.0.0.1/health?secret=x", "http://127.0.0.1/health#", "http://127.0.0.1/%68ealth", "http://127.0.0.1/health/"} {
		t.Run(u, func(t *testing.T) {
			var out, stderr bytes.Buffer
			if code := Execute(context.Background(), []string{"--healthcheck-url", u}, &out, &stderr, Dependencies{}); code != 1 || stderr.String() != "kindlesyncer: healthcheck failed\n" {
				t.Fatalf("code %d stderr %q", code, stderr.String())
			}
		})
	}
}

func TestHealthcheckTimeout(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer s.Close()
	start := time.Now()
	if checkHealth(context.Background(), s.URL+"/health") {
		t.Fatal("timeout succeeded")
	}
	if elapsed := time.Since(start); elapsed < 2500*time.Millisecond || elapsed > 5*time.Second {
		t.Fatalf("timeout took %s", elapsed)
	}
}

func TestHealthcheckHelpAndConflicts(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := Execute(context.Background(), []string{"--help"}, &out, &stderr, Dependencies{}); code != 0 || !strings.Contains(out.String(), "--healthcheck-url") {
		t.Fatal(code, out.String())
	}
	for _, args := range [][]string{{"--healthcheck-url", "http://127.0.0.1/health", "--config", ""}, {"--healthcheck-url", "http://127.0.0.1/health", "--once=false"}, {"--healthcheck-url", "http://127.0.0.1/health", "extra"}} {
		out.Reset()
		stderr.Reset()
		if code := Execute(context.Background(), args, &out, &stderr, Dependencies{}); code != 2 {
			t.Fatal(args, code)
		}
	}
}

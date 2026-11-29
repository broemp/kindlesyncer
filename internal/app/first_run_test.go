package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/config"
)

func TestCLIFirstRunBrowserSetupAndCancellation(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "master.key")
	if err := os.WriteFile(keyFile, bytes.Repeat([]byte{42}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	cfgFile := filepath.Join(dir, "config.json")
	cfgBody, _ := json.Marshal(map[string]any{"books": []any{}, "database": filepath.Join(dir, "state.db")})
	if err := os.WriteFile(cfgFile, cfgBody, 0600); err != nil {
		t.Fatal(err)
	}
	listeners := make(chan net.Listener, 1)
	a, k := &fakeAmazon{}, &fakeKosync{}
	deps := Dependencies{LookupEnv: func(name string) (string, bool) {
		switch name {
		case "KINDLESYNCER_API_TOKEN":
			return "admin-secret", true
		case "KINDLESYNCER_MASTER_KEY_FILE":
			return keyFile, true
		}
		return "", false
	}, Listen: func(network, address string) (net.Listener, error) {
		if address != "127.0.0.1:8765" {
			t.Errorf("non-loopback listener: %s", address)
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err == nil {
			listeners <- l
		}
		return l, err
	}, AmazonFactory: func(config.Credentials) (AmazonReader, error) { return a, nil }, KosyncFactory: func(config.Credentials) (KosyncReader, error) { return k, nil }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	var stdout, stderr bytes.Buffer
	go func() { done <- Execute(ctx, []string{"--config", cfgFile}, &stdout, &stderr, deps) }()
	var listener net.Listener
	select {
	case listener = <-listeners:
	case code := <-done:
		t.Fatalf("startup exited %d: %s", code, &stderr)
	case <-time.After(5 * time.Second):
		t.Fatal("first-run listener missing")
	}
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Timeout: 5 * time.Second, Transport: transport}
	base := "http://" + listener.Addr().String()
	do := func(method, path, body string, cookie *http.Cookie, csrf string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for _, path := range []string{"/", "/assets/app.css", "/assets/app.js", "/health"} {
		res := do("GET", path, "", nil, "")
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || len(body) == 0 || res.Header.Get("Content-Security-Policy") == "" {
			t.Fatal("public asset integration", path, res.StatusCode)
		}
	}
	res := do("GET", "/api/books", "", nil, "")
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatal("private data public")
	}
	res = do("POST", "/api/login", `{"token":"admin-secret"}`, nil, "")
	var login struct {
		CSRF string `json:"csrf_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&login); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || len(res.Cookies()) != 1 {
		t.Fatal("login failed")
	}
	cookie := res.Cookies()[0]
	res = do("GET", "/api/connections", "", cookie, "")
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(body), `"state":"not_configured"`) {
		t.Fatal(string(body))
	}
	res = do("PUT", "/api/connections/amazon", `{"cookie":"secret-cookie","device_session_token":"secret-token"}`, cookie, login.CSRF)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal("browser setup", res.StatusCode)
	}
	res = do("POST", "/api/connections/amazon/test", `{"asin":"B000000000"}`, cookie, login.CSRF)
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), `"state":"connected"`) || strings.Contains(string(body), "secret-cookie") {
		t.Fatal("provider setup/test", res.StatusCode, string(body))
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("cancel exit %d: %s", code, &stderr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CLI cancellation blocked")
	}
	if _, err := os.Stat(filepath.Join(dir, "state.db.credentials")); err != nil {
		t.Fatal("vault not persisted", err)
	}
}

func TestCLIOnceFirstRunAndPreCanceled(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{Books: []config.BookMapping{}, Database: filepath.Join(dir, "state.db"), Host: "127.0.0.1", Port: 8765, IntervalSeconds: 300, APITokenEnv: "API"}
	deps := Dependencies{LoadConfig: func(string) (config.Config, error) { return cfg, nil }, LookupEnv: func(name string) (string, bool) {
		if name == "API" {
			return "admin-secret", true
		}
		return "", false
	}, AmazonFactory: func(config.Credentials) (AmazonReader, error) {
		t.Error("unconfigured Amazon factory invoked")
		return nil, nil
	}, KosyncFactory: func(config.Credentials) (KosyncReader, error) {
		t.Error("unconfigured kosync factory invoked")
		return nil, nil
	}}
	var out, errout bytes.Buffer
	if code := Execute(context.Background(), []string{"--config", "injected", "--once"}, &out, &errout, deps); code != 0 {
		t.Fatal(code, errout.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, cfg, config.Credentials{}, false, deps); err != context.Canceled {
		t.Fatal("pre-canceled run", err)
	}
}

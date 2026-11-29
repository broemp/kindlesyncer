package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/amazon"
	"kindlesyncer/internal/config"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestNormalModeCancellationShutsDownServerAndRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	requestCanceled := make(chan struct{})
	a, err := amazon.New("cookie", "token", doerFunc(func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		close(requestCanceled)
		return nil, r.Context().Err()
	}))
	if err != nil {
		t.Fatal(err)
	}
	listeners := make(chan net.Listener, 1)
	deps := Dependencies{
		AmazonFactory: func(config.Credentials) (AmazonReader, error) { return a, nil },
		KosyncFactory: func(config.Credentials) (KosyncReader, error) { return &fakeKosync{}, nil },
		Listen: func(network, address string) (net.Listener, error) {
			l, e := net.Listen("tcp", "127.0.0.1:0")
			if e == nil {
				listeners <- l
			}
			return l, e
		},
	}
	cfg := config.Config{Database: filepath.Join(t.TempDir(), "state.sqlite"), Host: "127.0.0.1", Port: 8765, IntervalSeconds: 300, Books: []config.BookMapping{{ID: "b", ASIN: "B000000000", KosyncDocument: "doc"}}}
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, cfg, config.Credentials{APIToken: "token", AmazonCookie: "cookie", AmazonToken: "token", KosyncURL: "https://kosync.example", KosyncUser: "user", KosyncKey: "key"}, false, deps)
	}()
	var l net.Listener
	select {
	case l = <-listeners:
	case err := <-done:
		t.Fatalf("early exit: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener not created")
	}
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("early exit: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("request not started")
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + l.Addr().String() + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal(resp.Status)
	}
	cancel()
	select {
	case <-requestCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("request context not canceled")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop")
	}
	conn, err := net.DialTimeout("tcp", l.Addr().String(), time.Second)
	if err == nil {
		conn.Close()
		t.Fatal("listener still accepting after shutdown")
	}
}

func TestHTMLChallengePausesAmazonAcrossBooks(t *testing.T) {
	for _, prefix := range []string{"\f<html>", "\v<!doctype html>"} {
		t.Run(strings.TrimSpace(prefix), func(t *testing.T) {
			calls := 0
			transport := doerFunc(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(prefix))}, nil
			})
			a, err := amazon.New("cookie", "token", transport)
			if err != nil {
				t.Fatal(err)
			}
			_, err = a.ReadProgress(context.Background(), "B000000000")
			if !errors.Is(err, amazon.ErrChallenge) {
				t.Fatalf("expected challenge, got %v", err)
			}
			calls = 0
			k := &fakeKosync{}
			poll := PollingCallback(a, k, nil)
			for _, asin := range []string{"B000000000", "B000000001"} {
				r := poll(context.Background(), config.BookMapping{ASIN: asin, KosyncDocument: "doc"})
				if _, ok := r["kindle"]; ok {
					t.Fatal(r)
				}
				if v, ok := r["kosync"]; !ok || v != nil {
					t.Fatal(r)
				}
			}
			if calls != 1 || k.calls != 2 {
				t.Fatalf("calls: amazon=%d kosync=%d", calls, k.calls)
			}
		})
	}
}

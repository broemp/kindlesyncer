package app

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/amazon"
	"kindlesyncer/internal/config"
)

type blockingSetupAmazon struct{ entered, canceled chan struct{} }

func (a *blockingSetupAmazon) ReadProgress(ctx context.Context, _ string) (*amazon.Progress, error) {
	close(a.entered)
	<-ctx.Done()
	close(a.canceled)
	return nil, ctx.Err()
}
func TestCancellationStopsInFlightSetupRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &blockingSetupAmazon{make(chan struct{}), make(chan struct{})}
	listeners := make(chan net.Listener, 1)
	deps := Dependencies{AmazonFactory: func(config.Credentials) (AmazonReader, error) { return a, nil }, Listen: func(network, address string) (net.Listener, error) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err == nil {
			listeners <- l
		}
		return l, err
	}}
	cfg := config.Config{Database: filepath.Join(t.TempDir(), "state.db"), Host: "127.0.0.1", Port: 8765, IntervalSeconds: 300, Books: []config.BookMapping{}}
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, cfg, config.Credentials{APIToken: "admin", AmazonCookie: "cookie", AmazonToken: "token"}, false, deps)
	}()
	var l net.Listener
	select {
	case l = <-listeners:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener not created")
	}
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second}
	requestDone := make(chan struct{})
	go func() {
		defer close(requestDone)
		r, _ := http.NewRequest("POST", "http://"+l.Addr().String()+"/api/connections/amazon/test", strings.NewReader(`{"asin":"B000000000"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer admin")
		res, err := client.Do(r)
		if err == nil {
			res.Body.Close()
		}
	}()
	select {
	case <-a.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("setup read not started")
	}
	cancel()
	select {
	case <-a.canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("setup provider context not canceled")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server failed to shut down")
	}
	select {
	case <-requestDone:
	case <-time.After(5 * time.Second):
		t.Fatal("setup HTTP request not finished")
	}
}

package connect

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"kindlesyncer/internal/amazon"
	"kindlesyncer/internal/config"
	"kindlesyncer/internal/kosync"
)

type fakeAmazon struct {
	mu    sync.Mutex
	calls int
	err   error
	fetch func(context.Context) (*amazon.Progress, error)
}

func (f *fakeAmazon) ReadProgress(ctx context.Context, _ string) (*amazon.Progress, error) {
	f.mu.Lock()
	f.calls++
	e, fetch := f.err, f.fetch
	f.mu.Unlock()
	if fetch != nil {
		return fetch(ctx)
	}
	return &amazon.Progress{ASIN: "B000000000"}, e
}

type fakeKosync struct {
	calls, authCalls int
	err              error
}

func (f *fakeKosync) ReadProgress(context.Context, string) (*kosync.Progress, error) {
	f.calls++
	return nil, f.err
}
func (f *fakeKosync) Auth(context.Context) (bool, error) { f.authCalls++; return f.err == nil, f.err }
func testManager(t *testing.T, clock func() time.Time) (*Manager, *fakeAmazon, *fakeKosync) {
	t.Helper()
	a, k := &fakeAmazon{}, &fakeKosync{}
	m, err := NewManager(testVault(t), config.Credentials{}, Factories{Amazon: func(config.Credentials) (AmazonReader, error) { return a, nil }, Kosync: func(config.Credentials) (KosyncReader, error) { return k, nil }, Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	return m, a, k
}
func TestDynamicReconnectPolicyAndRestart(t *testing.T) {
	now := time.Unix(1000, 0)
	m, a, k := testManager(t, func() time.Time { return now })
	ctx := context.Background()
	book := config.BookMapping{ASIN: "B000000000", KosyncDocument: "doc"}
	if m.Status().Amazon.State != "not_configured" || len(m.Poll(ctx, book)) != 0 {
		t.Fatal("first-run should not fetch")
	}
	if err := m.SaveAmazon("cookie", "token"); err != nil {
		t.Fatal(err)
	}
	if err := m.SaveKosync("https://example.org", "user", "key"); err != nil {
		t.Fatal(err)
	}
	if m.Status().Amazon.State != "configured" {
		t.Fatal("save fabricated verification")
	}
	a.err = amazon.ErrChallenge
	m.Poll(ctx, book)
	m.Poll(ctx, book)
	if a.calls != 1 || k.calls != 2 || m.Status().Amazon.State != "challenge" || m.Status().Kosync.State != "connected" {
		t.Fatal(m.Status(), a.calls, k.calls)
	}
	a.err = nil
	if err := m.SaveAmazon("new-cookie", "new-token"); err != nil {
		t.Fatal(err)
	}
	m.Poll(ctx, book)
	if a.calls != 2 || m.Status().Amazon.State != "connected" {
		t.Fatal("save did not reset pause")
	}
	a.err = amazon.ErrRateLimit
	m.Poll(ctx, book)
	now = now.Add(59 * time.Second)
	m.Poll(ctx, book)
	if a.calls != 3 {
		t.Fatal("cooldown ignored")
	}
	now = now.Add(time.Second)
	m.Poll(ctx, book)
	if a.calls != 4 {
		t.Fatal("cooldown never expired")
	}
	if err := m.SaveAmazon("cookie", "token"); err != nil {
		t.Fatal(err)
	}
	a.err = amazon.ErrAuthentication
	m.Poll(ctx, book)
	if m.Status().Amazon.State != "needs_reauth" {
		t.Fatal(m.Status())
	}
	if err := m.TestKosync(ctx); err != nil || k.authCalls != 1 {
		t.Fatal("test did not use auth", err)
	}
	if err := m.Disconnect("amazon"); err != nil {
		t.Fatal(err)
	}
	before := a.calls
	m.Poll(ctx, book)
	if a.calls != before {
		t.Fatal("disconnected read")
	}
	// A stored deletion overrides env provisioning on subsequent process starts.
	m2, err := NewManager(m.vault, config.Credentials{AmazonCookie: "env-cookie", AmazonToken: "env-token"}, m.factories)
	if err != nil {
		t.Fatal(err)
	}
	if m2.Status().Amazon.State != "not_configured" || m2.Status().Kosync.State != "configured" {
		t.Fatal(m2.Status())
	}
}
func TestStaleReadDoesNotReconnectDeletedCredentials(t *testing.T) {
	m, a, _ := testManager(t, nil)
	entered, release := make(chan struct{}), make(chan struct{})
	a.fetch = func(context.Context) (*amazon.Progress, error) {
		close(entered)
		<-release
		return &amazon.Progress{}, nil
	}
	if err := m.SaveAmazon("cookie", "token"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := m.ReadAmazon(context.Background(), "B000000000"); done <- err }()
	<-entered
	if err := m.Disconnect("amazon"); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; !errors.Is(err, ErrUnavailable) {
		t.Fatal("stale read accepted", err)
	}
	if m.Status().Amazon.State != "not_configured" {
		t.Fatal(m.Status())
	}
}
func TestReadAndGateCancellationBounded(t *testing.T) {
	m, a, _ := testManager(t, nil)
	if err := m.SaveAmazon("cookie", "token"); err != nil {
		t.Fatal(err)
	}
	a.fetch = func(ctx context.Context) (*amazon.Progress, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("missing provider deadline")
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.ReadAmazon(ctx, "B000000000"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	m.agate <- struct{}{}
	ctx, cancel = context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if _, err := m.ReadAmazon(ctx, "B000000000"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	<-m.agate
}

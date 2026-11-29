package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/amazon"
	"kindlesyncer/internal/config"
	"kindlesyncer/internal/kosync"
	"kindlesyncer/internal/observer"
)

type fakeAmazon struct {
	calls  int
	err    error
	value  *amazon.Progress
	cancel context.CancelFunc
}

func (f *fakeAmazon) ReadProgress(ctx context.Context, _ string) (*amazon.Progress, error) {
	f.calls++
	if f.cancel != nil {
		f.cancel()
	}
	return f.value, f.err
}

type fakeKosync struct {
	calls int
	err   error
	value *kosync.Progress
}

func (f *fakeKosync) ReadProgress(ctx context.Context, _ string) (*kosync.Progress, error) {
	f.calls++
	return f.value, f.err
}

func TestCooldownAndPause(t *testing.T) {
	now := time.Unix(0, 0)
	a := &fakeAmazon{err: amazon.ErrRateLimit}
	k := &fakeKosync{}
	poll := PollingCallback(a, k, func() time.Time { return now })
	b := config.BookMapping{ASIN: "B000000000", KosyncDocument: "doc"}
	for _, seconds := range []int{60, 120, 240, 480, 960, 1920, 3600, 3600} {
		before := a.calls
		r := poll(context.Background(), b)
		if _, ok := r["kindle"]; ok || r["kosync"] != nil || a.calls != before+1 {
			t.Fatal(r, a.calls)
		}
		now = now.Add(time.Duration(seconds-1) * time.Second)
		poll(context.Background(), b)
		if a.calls != before+1 {
			t.Fatal("cooldown not shared")
		}
		now = now.Add(time.Second)
	}
	a.err = nil
	a.value = &amazon.Progress{ASIN: b.ASIN}
	poll(context.Background(), b)
	a.err = amazon.ErrNetwork
	poll(context.Background(), b)
	now = now.Add(59 * time.Second)
	before := a.calls
	poll(context.Background(), b)
	if a.calls != before {
		t.Fatal("backoff not reset")
	}
	now = now.Add(time.Second)
	a.err = amazon.ErrChallenge
	poll(context.Background(), b)
	now = now.Add(24 * time.Hour)
	before = a.calls
	poll(context.Background(), b)
	if a.calls != before {
		t.Fatal("challenge did not pause")
	}
	k.err = kosync.ErrAuthentication
	poll(context.Background(), b)
	before = k.calls
	poll(context.Background(), b)
	if k.calls != before {
		t.Fatal("kosync auth did not pause")
	}
}
func TestCancellationNoSuccess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &fakeAmazon{value: &amazon.Progress{}, cancel: cancel}
	k := &fakeKosync{}
	r := PollingCallback(a, k, nil)(ctx, config.BookMapping{})
	if len(r) != 0 || k.calls != 0 {
		t.Fatal(r, k.calls)
	}
}
func TestIndependentFailure(t *testing.T) {
	a := &fakeAmazon{err: errors.New("secret")}
	k := &fakeKosync{}
	r := PollingCallback(a, k, nil)(context.Background(), config.BookMapping{})
	if _, ok := r["kindle"]; ok {
		t.Fatal(r)
	}
	if v, ok := r["kosync"]; !ok || v != nil {
		t.Fatal(r)
	}
}
func TestOncePersistence(t *testing.T) {
	cfg := config.Config{Database: filepath.Join(t.TempDir(), "private", "state.sqlite"), Host: "127.0.0.1", Port: 8765, IntervalSeconds: 300, Books: []config.BookMapping{{ID: "b", ASIN: "B000000000", KosyncDocument: "doc"}}}
	a := &fakeAmazon{value: &amazon.Progress{ASIN: "B000000000", Position: "raw"}}
	k := &fakeKosync{}
	deps := Dependencies{AmazonFactory: func(config.Credentials) (AmazonReader, error) { return a, nil }, KosyncFactory: func(config.Credentials) (KosyncReader, error) { return k, nil }}
	creds := config.Credentials{AmazonCookie: "cookie", AmazonToken: "token", KosyncURL: "https://kosync.example", KosyncUser: "user", KosyncKey: "key"}
	if err := Run(context.Background(), cfg, creds, true, deps); err != nil {
		t.Fatal(err)
	}
	// A later failure preserves Kindle's last value while kosync remains fresh null.
	a.err = errors.New("provider failure")
	if err := Run(context.Background(), cfg, creds, true, deps); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(cfg.Database)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal(info, err)
	}
	o, err := observer.New(cfg, func(context.Context, config.BookMapping) map[string]any { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	books, err := o.Books(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(books)
	if err != nil {
		t.Fatal(err)
	}
	var decoded []struct {
		Sources map[string]struct {
			Value any  `json:"value"`
			Stale bool `json:"stale"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil || len(decoded) != 1 {
		t.Fatal(string(data), err)
	}
	kindle, kosync := decoded[0].Sources["kindle"], decoded[0].Sources["kosync"]
	if !kindle.Stale || !strings.Contains(string(data), `"raw"`) || kosync.Stale || kosync.Value != nil {
		t.Fatal(string(data))
	}
}
func TestCLIHelpAndSanitization(t *testing.T) {
	var out, errout bytes.Buffer
	if code := Execute(context.Background(), []string{"--help"}, &out, &errout, Dependencies{}); code != 0 || !strings.Contains(out.String(), "--config") {
		t.Fatal(code, out.String(), errout.String())
	}
	out.Reset()
	errout.Reset()
	deps := Dependencies{LoadConfig: func(string) (config.Config, error) { return config.Config{}, errors.New("secret /private/path") }}
	if code := Execute(context.Background(), []string{"--config", "secret"}, &out, &errout, deps); code == 0 || strings.Contains(errout.String(), "secret") {
		t.Fatal(code, errout.String())
	}
}

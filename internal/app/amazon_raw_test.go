package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/config"
)

func TestAmazonRawDebugDeadline(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct {
		value                     string
		present, enabled, invalid bool
	}{
		{"", false, false, false}, {now.Add(time.Minute).Format(time.RFC3339), true, true, false},
		{now.Add(15 * time.Minute).Format(time.RFC3339), true, true, false}, {now.Add(15*time.Minute + time.Nanosecond).Format(time.RFC3339Nano), true, false, true},
		{now.Format(time.RFC3339), true, false, false}, {now.Add(-time.Hour).Format(time.RFC3339), true, false, false},
		{"", true, false, true}, {"SECRET-MARKER", true, false, true}, {"2026-01-02T03:05:05+00:00", true, false, true}, {strings.Repeat("SECRET-MARKER", 1000), true, false, true},
	} {
		until, err := amazonRawDebugDeadline(func(name string) (string, bool) {
			if name != "KINDLESYNCER_AMAZON_RAW_DEBUG_UNTIL" {
				t.Fatal("wrong environment lookup")
			}
			return tc.value, tc.present
		}, func() time.Time { return now })
		if (err != nil) != tc.invalid || !until.IsZero() != tc.enabled {
			t.Fatal("bad raw deadline behavior")
		}
		if err != nil && strings.Contains(err.Error(), "SECRET-MARKER") {
			t.Fatal("raw config echoed")
		}
	}
	var out, stderr bytes.Buffer
	deps := Dependencies{LoadConfig: func(string) (config.Config, error) { return config.Config{}, nil }, LookupEnv: func(name string) (string, bool) {
		switch name {
		case "KINDLESYNCER_AMAZON_DEBUG_UNTIL":
			return "", false
		case "KINDLESYNCER_AMAZON_RAW_DEBUG_UNTIL":
			return "SECRET-MARKER", true
		default:
			t.Fatal("read credentials before raw config rejection")
			return "", false
		}
	}}
	if code := Execute(context.Background(), []string{"--config", "synthetic"}, &out, &stderr, deps); code != 1 || out.Len() != 0 || stderr.String() != "kindlesyncer: unable to start or run observer\n" {
		t.Fatal("invalid raw config did not fail closed")
	}
	if startAmazonRawDebug(time.Time{}, nil, &out) != nil || out.Len() != 0 {
		t.Fatal("unset raw config accessed filesystem or logged")
	}
}

type fakeRawLifecycle struct{ closed bool }

func (*fakeRawLifecycle) Active() bool                                    { return false }
func (*fakeRawLifecycle) WithConsent(ctx context.Context) context.Context { return ctx }
func (f *fakeRawLifecycle) Close()                                        { f.closed = true }
func TestAmazonRawLifecycleOnAllEarlyAppExits(t *testing.T) {
	for _, oidc := range []bool{false, true} {
		capture := &fakeRawLifecycle{}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		creds := config.Credentials{}
		if oidc {
			creds.Auth.Mode = "oidc"
		}
		if err := Run(ctx, config.Config{}, creds, false, Dependencies{LibraryRaw: capture}); err == nil || !capture.closed {
			t.Fatal("app did not close raw sink on cancellation/early exit")
		}
	}
}

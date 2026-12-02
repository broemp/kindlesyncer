package app

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/config"
)

func TestAmazonDebugExpiryConfiguration(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct {
		name, value               string
		present, enabled, invalid bool
	}{
		{"absent", "", false, false, false},
		{"valid", now.Add(time.Minute).Format(time.RFC3339), true, true, false},
		{"hour boundary", now.Add(time.Hour).Format(time.RFC3339), true, true, false},
		{"fraction", now.Add(time.Second + time.Millisecond).Format(time.RFC3339Nano), true, true, false},
		{"expired", now.Add(-time.Hour).Format(time.RFC3339), true, false, false},
		{"at expiry", now.Format(time.RFC3339), true, false, false},
		{"too far", now.Add(time.Hour + time.Second).Format(time.RFC3339), true, false, true},
		{"empty", "", true, false, true},
		{"offset", "2026-01-02T03:05:05+00:00", true, false, true},
		{"malformed", "REFRESH-MARKER\nmalformed", true, false, true},
		{"oversized", strings.Repeat("REFRESH-MARKER", 5000), true, false, true},
		{"invalid date", "2026-02-31T03:05:05Z", true, false, true},
		{"comma", "2026-01-02T03:05:05,1Z", true, false, true},
		{"single hour", "2026-01-02T3:05:05Z", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lookups := 0
			var out bytes.Buffer
			opts, err := amazonDebugOptions(func(name string) (string, bool) {
				lookups++
				if name != "KINDLESYNCER_AMAZON_DEBUG_UNTIL" {
					t.Fatal("looked up provider credentials")
				}
				return tc.value, tc.present
			}, func() time.Time { return now }, &out)
			if (err != nil) != tc.invalid || (opts.Printf != nil) != tc.enabled || lookups != 1 || out.Len() != 0 {
				t.Fatal("bad expiry behavior")
			}
			if err != nil && strings.Contains(err.Error(), "REFRESH-MARKER") {
				t.Fatal("bad config echoed")
			}
			if tc.enabled {
				if !opts.Until.After(now) || opts.Until.After(now.Add(time.Hour)) {
					t.Fatal("wrong deadline")
				}
				opts.Printf("%s", `{"event":"amazon_library_trace"}`)
				if !strings.Contains(out.String(), `{"event":"amazon_library_trace"}`) || strings.Count(out.String(), "\n") != 1 {
					t.Fatal("dedicated stdout logger missing")
				}
			}
		})
	}
}

func TestAmazonDebugDoesNotTraceOtherProvidersOrPoll(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var logs bytes.Buffer
	opts, err := amazonDebugOptions(func(string) (string, bool) { return now.Add(time.Minute).Format(time.RFC3339), true }, func() time.Time { return now }, &logs)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Database: filepath.Join(t.TempDir(), "state.sqlite"), Host: "127.0.0.1", Port: 8765, IntervalSeconds: 300, Books: []config.BookMapping{{ID: "synthetic", ASIN: "B000000000", KosyncDocument: "synthetic"}}}
	a, k := &fakeAmazon{}, &fakeKosync{}
	deps := Dependencies{Clock: func() time.Time { return now }, LibraryDebug: opts, AmazonFactory: func(config.Credentials) (AmazonReader, error) { return a, nil }, KosyncFactory: func(config.Credentials) (KosyncReader, error) { return k, nil }}
	creds := config.Credentials{AmazonCookie: "COOKIE-MARKER", AmazonToken: "TOKEN-MARKER", KosyncURL: "https://synthetic.invalid", KosyncUser: "USER-MARKER", KosyncKey: "KEY-MARKER"}
	if err := Run(context.Background(), cfg, creds, true, deps); err != nil || a.calls != 1 || k.calls != 1 || logs.Len() != 0 {
		t.Fatal("debug scope spread beyond explicit catalog action")
	}
}

func TestAmazonDebugCLIRejectsBeforeCredentialLookup(t *testing.T) {
	var out, stderr bytes.Buffer
	deps := Dependencies{LoadConfig: func(string) (config.Config, error) { return config.Config{}, nil }, LookupEnv: func(name string) (string, bool) {
		if name != "KINDLESYNCER_AMAZON_DEBUG_UNTIL" {
			t.Fatal("credentials consulted despite invalid debug config")
		}
		return "REFRESH-MARKER", true
	}}
	if code := Execute(context.Background(), []string{"--config", "synthetic"}, &out, &stderr, deps); code != 1 || out.Len() != 0 || stderr.String() != "kindlesyncer: unable to start or run observer\n" {
		t.Fatal("CLI config rejection changed")
	}
}

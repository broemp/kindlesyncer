package observer

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/config"
)

func TestLiteralDatabasePaths(t *testing.T) {
	for _, name := range []string{"state.sqlite?x=1", "state#name.sqlite", "file:state?mode=memory", "state%2fname"} {
		t.Run(name, func(t *testing.T) {
			c := testConfig(t)
			dir := filepath.Join(filepath.Dir(c.Database), "private")
			c.Database = filepath.Join(dir, name)
			poll := func(context.Context, config.BookMapping) map[string]any { return map[string]any{"kindle": "persisted"} }
			o, err := New(c, poll)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = o.PollOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err = o.Close(); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(c.Database)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("file: %v %v", info, err)
			}
			di, err := os.Stat(dir)
			if err != nil || di.Mode().Perm() != 0700 {
				t.Fatalf("dir: %v %v", di, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 || entries[0].Name() != name {
				t.Fatalf("unexpected files: %v %v", entries, err)
			}
			o, err = New(c, poll)
			if err != nil {
				t.Fatal(err)
			}
			defer o.Close()
			books, err := o.Books(context.Background())
			if err != nil || books[0].Sources["kindle"].Value != "persisted" {
				t.Fatal(books, err)
			}
		})
	}
}
func TestASCIIObservationSizeAndRetention(t *testing.T) {
	cases := []struct {
		name, unit string
		count      int
		good       bool
	}{{"html", "<", 65534, true}, {"html-over", "<", 65535, false}, {"accent", "é", 10922, true}, {"accent-over", "é", 10923, false}, {"nonbmp", "😀", 5461, true}, {"nonbmp-over", "😀", 5462, false}, {"control", "\x01", 10922, true}, {"control-over", "\x01", 10923, false}, {"newline", "\n", 32767, true}, {"newline-over", "\n", 32768, false}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testConfig(t)
			value := "old"
			o, err := New(c, func(context.Context, config.BookMapping) map[string]any { return map[string]any{"kindle": value} })
			if err != nil {
				t.Fatal(err)
			}
			defer o.Close()
			o.PollOnce(context.Background())
			value = strings.Repeat(tc.unit, tc.count)
			if _, err = o.PollOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			books, err := o.Books(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			s := books[0].Sources["kindle"]
			if tc.good && (s.Stale || s.Value != value) {
				t.Fatal("valid size rejected")
			}
			if !tc.good && (!s.Stale || s.Value != "old" || s.Error == nil) {
				t.Fatal("oversized value not stale/retained", s.Stale)
			}
		})
	}
}
func TestExactTargetsAndMappedHost(t *testing.T) {
	c := testConfig(t)
	o, err := New(c, func(context.Context, config.BookMapping) map[string]any { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	s, err := NewServer(o, "token")
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"http://localhost/health", "http://localhost/api/books", "/health?", "/hea%6cth", "/api/books?token=x"} {
		r := httptest.NewRequest("GET", target, nil)
		r.Header.Set("Authorization", "Bearer token")
		w := httptest.NewRecorder()
		s.Handler.ServeHTTP(w, r)
		if w.Code != 404 {
			t.Fatalf("%s: %d", target, w.Code)
		}
	}
	o.cfg.Host = "::ffff:127.0.0.1"
	if _, err = NewServer(o, "token"); err == nil {
		t.Fatal("mapped IPv6 accepted")
	}
}
func TestPollerRecoveryAndCancellation(t *testing.T) {
	c := testConfig(t)
	o, err := New(c, func(context.Context, config.BookMapping) map[string]any { return map[string]any{"kindle": "ok"} })
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	_, err = o.db.Exec("DROP TABLE observations")
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{}, 2)
	next := make(chan struct{})
	o.wait = func(ctx context.Context, _ time.Duration) bool {
		entered <- struct{}{}
		select {
		case <-ctx.Done():
			return false
		case <-next:
			return true
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err = o.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err = o.Start(ctx); err == nil {
		t.Fatal("double start")
	}
	<-entered
	s := o.Status()
	if !s.PollerAlive || s.LastPollError == nil || *s.LastPollError != "storage unavailable" {
		t.Fatal(s)
	}
	_, err = o.db.Exec(`CREATE TABLE observations (book_id TEXT NOT NULL, asin TEXT NOT NULL, document TEXT NOT NULL, source TEXT NOT NULL, value TEXT, observed_at TEXT, stale INTEGER NOT NULL, error TEXT, PRIMARY KEY(book_id, source))`)
	if err != nil {
		t.Fatal(err)
	}
	next <- struct{}{}
	<-entered
	s = o.Status()
	if s.LastPollError != nil || !s.PollerAlive {
		t.Fatal(s)
	}
	cancel()
	o.Stop()
	if o.Status().PollerAlive {
		t.Fatal("still alive")
	}
	if err = o.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-entered
	o.Stop()
	if o.Status().PollerAlive {
		t.Fatal("stop failed")
	}
}
func TestPruneRemoved(t *testing.T) {
	c := testConfig(t)
	o, err := New(c, func(context.Context, config.BookMapping) map[string]any {
		return map[string]any{"kindle": json.Number("123")}
	})
	if err != nil {
		t.Fatal(err)
	}
	o.PollOnce(context.Background())
	o.Close()
	c.Books = nil
	o, err = New(c, func(context.Context, config.BookMapping) map[string]any { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	var n int
	if err = o.db.QueryRow("SELECT count(*) FROM observations").Scan(&n); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal(n)
	}
}

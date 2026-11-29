package observer

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"kindlesyncer/internal/config"
)

func testConfig(t *testing.T) config.Config {
	return config.Config{Database: filepath.Join(t.TempDir(), "state.db"), Host: "127.0.0.1", IntervalSeconds: 30, Books: []config.BookMapping{{ID: "one", ASIN: "B000000000", KosyncDocument: "doc"}}}
}
func TestPersistenceAndPrune(t *testing.T) {
	ctx := context.Background()
	c := testConfig(t)
	phase := 0
	o, e := New(c, func(context.Context, config.BookMapping) map[string]any {
		if phase == 0 {
			return map[string]any{"kindle": map[string]any{"position": 42}, "kosync": nil}
		}
		return map[string]any{}
	})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = o.PollOnce(ctx); e != nil {
		t.Fatal(e)
	}
	phase++
	if _, e = o.PollOnce(ctx); e != nil {
		t.Fatal(e)
	}
	o.Close()
	o, e = New(c, func(context.Context, config.BookMapping) map[string]any { return nil })
	if e != nil {
		t.Fatal(e)
	}
	books, e := o.Books(ctx)
	if e != nil {
		t.Fatal(e)
	}
	k := books[0].Sources["kindle"]
	if !k.Stale || k.Value.(map[string]any)["position"] != json.Number("42") {
		t.Fatal(k)
	}
	if !books[0].Sources["kosync"].Stale || books[0].Sources["kosync"].Value != nil {
		t.Fatal(books)
	}
	o.Close()
	c.Books[0].ASIN = "B111111111"
	o, e = New(c, func(context.Context, config.BookMapping) map[string]any { return map[string]any{"kosync": nil} })
	if e != nil {
		t.Fatal(e)
	}
	defer o.Close()
	books, e = o.Books(ctx)
	if e != nil || books[0].Sources["kindle"].Value != nil {
		t.Fatal(books, e)
	}
	o.PollOnce(ctx)
	books, _ = o.Books(ctx)
	if books[0].Sources["kosync"].Stale {
		t.Fatal(books)
	}
}
func TestLegacyAndServer(t *testing.T) {
	c := testConfig(t)
	db, e := sql.Open("sqlite", c.Database)
	if e != nil {
		t.Fatal(e)
	}
	_, e = db.Exec(`CREATE TABLE observations (book_id TEXT NOT NULL, asin TEXT NOT NULL, document TEXT NOT NULL, source TEXT NOT NULL, value TEXT, observed_at TEXT, stale INTEGER NOT NULL, error TEXT, PRIMARY KEY(book_id, source)); INSERT INTO observations VALUES ('one','B000000000','doc','kindle','{"position":7}','2020-01-01T00:00:00+00:00',0,NULL)`)
	if e != nil {
		t.Fatal(e)
	}
	db.Close()
	o, e := New(c, func(context.Context, config.BookMapping) map[string]any { return nil })
	if e != nil {
		t.Fatal(e)
	}
	defer o.Close()
	b, e := o.Books(context.Background())
	if e != nil || b[0].Sources["kindle"].Value.(map[string]any)["position"] != json.Number("7") {
		t.Fatal(b, e)
	}
	s, e := NewServer(o, "token")
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		method, path, auth string
		code               int
	}{{"GET", "/health", "", 200}, {"GET", "/api/books", "", 401}, {"GET", "/api/books", "Bearer token", 200}, {"GET", "/api/books?x=1", "Bearer token", 404}, {"POST", "/api/books", "Bearer token", 405}} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		s.Handler.ServeHTTP(w, r)
		if w.Code != tc.code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(tc, w.Code)
		}
		var v any
		if json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal(w.Body)
		}
	}
	_, e = o.db.Exec("DROP TABLE observations")
	if e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest(http.MethodGet, "/api/books", nil)
	r.Header.Set("Authorization", "Bearer token")
	w := httptest.NewRecorder()
	s.Handler.ServeHTTP(w, r)
	if w.Code != 503 || strings.Contains(w.Body.String(), "observations") {
		t.Fatal(w.Code, w.Body)
	}
}
func TestNonOverlapCancel(t *testing.T) {
	c := testConfig(t)
	entered := make(chan struct{})
	o, e := New(c, func(ctx context.Context, _ config.BookMapping) map[string]any {
		close(entered)
		<-ctx.Done()
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	defer o.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); o.PollOnce(ctx) }()
	<-entered
	if ran, e := o.PollOnce(context.Background()); ran || e != nil {
		t.Fatal(ran, e)
	}
	if !o.Status().Polling {
		t.Fatal("not polling")
	}
	cancel()
	<-done
	if o.Status().Polling {
		t.Fatal("still polling")
	}
}

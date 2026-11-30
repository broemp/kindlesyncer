package observer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"kindlesyncer/internal/config"
)

func TestMappingPersistenceCommitPointAndFailureIsolation(t *testing.T) {
	ctx := context.Background()
	cfg := testConfig(t)
	o, e := New(cfg, func(context.Context, config.BookMapping) map[string]any { return map[string]any{"kindle": 42} })
	if e != nil {
		t.Fatal(e)
	}
	defer o.Close()
	if _, e = o.PollOnce(ctx); e != nil {
		t.Fatal(e)
	}
	before, e := o.Books(ctx)
	if e != nil {
		t.Fatal(e)
	}
	original, _ := json.Marshal(before)
	replacement := []config.BookMapping{{ID: "two", ASIN: "B000000002", KosyncDocument: "other"}}
	failure := errors.New("fixture persistence failure")
	if e = o.ReplaceMappings(ctx, replacement, func([]config.BookMapping) (bool, error) { return false, failure }); !errors.Is(e, failure) {
		t.Fatal(e)
	}
	after, e := o.Books(ctx)
	if e != nil {
		t.Fatal(e)
	}
	unchanged, _ := json.Marshal(after)
	if string(original) != string(unchanged) || o.Mappings()[0].ID != "one" {
		t.Fatal("failed pre-commit write affected observations/mappings")
	}
	if e = o.ReplaceMappings(ctx, replacement, func([]config.BookMapping) (bool, error) { return true, failure }); !errors.Is(e, failure) {
		t.Fatal(e)
	}
	if o.Mappings()[0].ID != "two" {
		t.Fatal("memory diverged from committed disk state")
	}
	replacement[0].ID = "mutated-after-call"
	if o.Mappings()[0].ID != "two" {
		t.Fatal("retained caller-owned mapping slice")
	}
	books, e := o.Books(ctx)
	if e != nil || len(books) != 1 || books[0].ID != "two" || books[0].Sources["kindle"].Value != nil {
		t.Fatal(books, e)
	}
}
func TestBooksNeverReusesObservationsFromDifferentMapping(t *testing.T) {
	ctx := context.Background()
	cfg := testConfig(t)
	o, e := New(cfg, func(context.Context, config.BookMapping) map[string]any { return nil })
	if e != nil {
		t.Fatal(e)
	}
	defer o.Close()
	_, e = o.db.Exec(`INSERT INTO observations VALUES ('one','B000000009','different','kindle','42','old',0,NULL)`)
	if e != nil {
		t.Fatal(e)
	}
	books, e := o.Books(ctx)
	if e != nil || books[0].Sources["kindle"].Value != nil || !books[0].Sources["kindle"].Stale {
		t.Fatal("wrong mapping leaked", books, e)
	}
	if _, e = o.PollOnce(ctx); e != nil {
		t.Fatal(e)
	}
	books, e = o.Books(ctx)
	if e != nil || books[0].Sources["kindle"].Value != nil || books[0].Sources["kindle"].ObservedAt != nil {
		t.Fatal("failed poll retained another mapping's value", books, e)
	}
}

func TestLegacyMappingsAreReadableButStatic(t *testing.T) {
	o, e := New(testConfig(t), func(context.Context, config.BookMapping) map[string]any { return nil })
	if e != nil {
		t.Fatal(e)
	}
	defer o.Close()
	server, e := NewServer(o, "legacy-token")
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range []struct {
		method, path string
		want         int
	}{{"GET", "/api/auth", 200}, {"GET", "/api/mappings", 200}, {"PUT", "/api/mappings", 405}} {
		req := httptest.NewRequest(x.method, x.path, strings.NewReader(`{"books":[]}`))
		req.Header.Set("Authorization", "Bearer legacy-token")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, req)
		if w.Code != x.want {
			t.Fatal(x, w.Code, w.Body)
		}
		if x.path == "/api/auth" && (!strings.Contains(w.Body.String(), `"mode":"legacy"`) || !strings.Contains(w.Body.String(), `"mapping_management":false`)) {
			t.Fatal(w.Body)
		}
	}
	if len(o.Mappings()) != 1 {
		t.Fatal("legacy PUT modified static mappings")
	}
}

package kosync

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProgressNotFoundIsNarrow(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "synthetic", http.StatusNotFound) }))
	defer server.Close()
	c, err := New(server.URL, "user", "key", "device", "device", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.ReadProgress(context.Background(), "document"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read: %v", err)
	}
	if _, err = c.Auth(context.Background()); !errors.Is(err, ErrProtocol) || errors.Is(err, ErrNotFound) {
		t.Fatalf("auth: %v", err)
	}
	if _, err = c.WriteProgress(context.Background(), "document", "position", 0.2); !errors.Is(err, ErrProtocol) || errors.Is(err, ErrNotFound) {
		t.Fatalf("write: %v", err)
	}
}

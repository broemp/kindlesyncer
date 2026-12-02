package connect

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
)

func TestPreviewSharesNativeSlotWithLibrary(t *testing.T) {
	for _, first := range []string{"preview", "library"} {
		t.Run(first, func(t *testing.T) {
			f := newPreviewWire(t)
			h, m, c, s := previewReal(t, f, "A")
			m.factories.Gate = make(chan struct{}, 1)
			entered, release := make(chan struct{}), make(chan struct{})
			m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
				return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) {
					close(entered)
					<-release
					return libraryResult(), nil
				}), nil
			}
			done := make(chan int, 1)
			if first == "preview" {
				f.pause("native")
				go func() { done <- request(h, "POST", "/api/sync/preview", previewWireBody, c, s, nil).Code }()
				<-f.entered
				if len(m.factories.Gate) != 1 {
					t.Fatal("aggregate gate not held during native read")
				}
				if w := request(h, "POST", "/api/connections/registration/library", `{}`, c, s, nil); w.Code != 429 {
					t.Fatal(w.Code)
				}
				if w := request(h, "POST", probePath, probeBody, c, s, nil); w.Code != 429 {
					t.Fatal(w.Code)
				}
				close(f.release)
				if code := <-done; code != 200 {
					t.Fatal(code)
				}
				if w := request(h, "POST", probePath, probeBody, c, s, nil); w.Code != 429 {
					t.Fatal(w.Code)
				}
				if len(f.snapshot()) != 2 {
					t.Fatal(f.snapshot())
				}
			} else {
				go func() { done <- request(h, "POST", "/api/connections/registration/library", `{}`, c, s, nil).Code }()
				<-entered
				if w := request(h, "POST", "/api/sync/preview", previewWireBody, c, s, nil); w.Code != 429 {
					t.Fatal(w.Code)
				}
				if len(f.snapshot()) != 0 {
					t.Fatal(f.snapshot())
				}
				close(release)
				if code := <-done; code != 200 {
					t.Fatal(code)
				}
				if w := request(h, "POST", "/api/sync/preview", previewWireBody, c, s, nil); w.Code != 200 {
					t.Fatal(w.Code, w.Body)
				}
				if len(f.snapshot()) != 2 {
					t.Fatal(f.snapshot())
				}
			}
		})
	}
}
func TestPreviewGatesBoundedAndNativeBucketPreflight(t *testing.T) {
	for _, gate := range []string{"target", "aggregate"} {
		t.Run(gate, func(t *testing.T) {
			f := newPreviewWire(t)
			h, m, c, s := previewReal(t, f, "A")
			if gate == "target" {
				m.kgate <- struct{}{}
			} else {
				m.factories.Gate = make(chan struct{}, 1)
				m.factories.Gate <- struct{}{}
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			r := httptest.NewRequest("POST", "/api/sync/preview", strings.NewReader(previewWireBody)).WithContext(ctx)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-CSRF-Token", s)
			r.AddCookie(c)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code == 200 || len(f.snapshot()) != 0 {
				t.Fatal(w.Code, f.snapshot())
			}
			if gate == "target" {
				<-m.kgate
				m.mu.Lock()
				until := m.nativeUntil
				m.mu.Unlock()
				if !until.IsZero() {
					t.Fatal("target gate consumed native bucket")
				}
			} else {
				<-m.factories.Gate
			}
		})
	}
}

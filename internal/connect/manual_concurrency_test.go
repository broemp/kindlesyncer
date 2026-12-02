package connect

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/kosync"
)

func manualContextRequest(h *Handler, ctx context.Context, path, body string, c *http.Cookie, s string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader(body)).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", s)
	r.AddCookie(c)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestManualInFlightBoundaries(t *testing.T) {
	for _, phase := range []string{"prepare", "precheck", "put", "readback"} {
		for _, boundary := range []string{"credentials", "logout", "cancel"} {
			t.Run(phase+"/"+boundary, func(t *testing.T) {
				entered, release := make(chan struct{}), make(chan struct{})
				k := &manualTestClient{}
				k.read = func(_ context.Context, n int, _ string) (*kosync.Progress, error) {
					if phase == "prepare" && n == 1 || phase == "precheck" && n == 2 || phase == "readback" && n == 3 {
						close(entered)
						<-release
					}
					if n == 3 {
						return manualDesired(), nil
					}
					return manualBaseline(), nil
				}
				k.write = func(_ context.Context, doc, _ string, _ float64) (*kosync.WriteResult, error) {
					if phase == "put" {
						close(entered)
						<-release
					}
					return &kosync.WriteResult{Document: doc, Acknowledgement: "grimmory_status"}, nil
				}
				h, m, c, s := manualHandler(t, k)
				path, body := "/api/sync/manual/prepare", manualPrepareBody
				if phase != "prepare" {
					p := prepareManual(t, h, c, s)
					path, body = "/api/sync/manual/commit", manualCommitBody(p.Token, false)
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				done := make(chan *httptest.ResponseRecorder, 1)
				go func() { done <- manualContextRequest(h, ctx, path, body, c, s) }()
				select {
				case <-entered:
				case <-time.After(3 * time.Second):
					t.Fatal("expected provider phase not entered")
				}
				status := 409
				switch boundary {
				case "credentials":
					if err := m.SaveKosync("https://other.example.com/api/koreader", "OtherReader", "other-synthetic-key"); err != nil {
						t.Fatal(err)
					}
				case "logout":
					if w := request(h, "DELETE", "/api/session", "", c, s, nil); w.Code != 200 {
						t.Fatal("logout failed")
					}
					status = 401
				case "cancel":
					cancel()
					status = 503
				}
				close(release)
				var w *httptest.ResponseRecorder
				select {
				case w = <-done:
				case <-time.After(3 * time.Second):
					t.Fatal("boundary response blocked")
				}
				attempted := phase == "put" || phase == "readback"
				r := checkManualResult(t, w, status, "", attempted, false)
				if attempted && len(r.Warnings) == 0 {
					t.Fatal("cancellation/logout cannot imply a sent write was undone")
				}
				for _, private := range []string{"plan_token", "/body/p[2].0", "ExampleDoc_1", "grimmory_status", "synthetic-key"} {
					if strings.Contains(w.Body.String(), private) {
						t.Fatal("stale result crossed a session/credential boundary")
					}
				}
				wantWrites := int32(0)
				if attempted {
					wantWrites = 1
				}
				if k.writes.Load() != wantWrites {
					t.Fatal("boundary dispatched an unexpected write")
				}
				if phase == "put" && k.reads.Load() != 2 {
					t.Fatal("readback must not run through ended/replaced credentials")
				}
				m.mu.Lock()
				defer m.mu.Unlock()
				if len(m.manualPlans) != 0 {
					t.Fatal("stale prepare or consumed commit retained a plan")
				}
			})
		}
	}
}

func TestManualSingleUseConcurrentCommit(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	k := &manualTestClient{read: func(_ context.Context, n int, _ string) (*kosync.Progress, error) {
		if n == 2 {
			close(entered)
			<-release
		}
		if n == 3 {
			return manualDesired(), nil
		}
		return manualBaseline(), nil
	}}
	h, m, c, s := manualHandler(t, k)
	p := prepareManual(t, h, c, s)
	done := make(chan *httptest.ResponseRecorder, 2)
	go func() { done <- commitManual(h, c, s, p.Token, false) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("first commit did not enter precheck")
	}
	if len(m.kgate) != 1 {
		t.Fatal("commit must own the per-manager KOSync serialization gate")
	}
	go func() { done <- commitManual(h, c, s, p.Token, false) }()
	close(release)
	statuses := map[int]int{}
	for i := 0; i < 2; i++ {
		select {
		case w := <-done:
			statuses[w.Code]++
		case <-time.After(3 * time.Second):
			t.Fatal("concurrent commit blocked")
		}
	}
	if statuses[200] != 1 || statuses[409] != 1 || k.writes.Load() != 1 || k.reads.Load() != 3 {
		t.Fatal("concurrent reuse must perform only one PUT and one reconciliation")
	}
}

func TestManualBlockedGatesAndCredentialState(t *testing.T) {
	for _, gate := range []string{"manager", "aggregate", "needs_reauth", "unwritable"} {
		t.Run(gate, func(t *testing.T) {
			k := &manualTestClient{}
			h, m, c, s := manualHandler(t, k)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			want := 503
			switch gate {
			case "manager":
				m.kgate <- struct{}{}
				cancel()
				defer func() { <-m.kgate }()
			case "aggregate":
				m.factories.Gate = make(chan struct{}, 1)
				m.factories.Gate <- struct{}{}
				ctx, cancel = context.WithTimeout(context.Background(), 20*time.Millisecond)
				defer cancel()
			case "needs_reauth":
				m.ks.status.State = "needs_reauth"
				want = 409
			case "unwritable":
				m.k = &fakeKosync{}
				want = 409
			}
			w := manualContextRequest(h, ctx, "/api/sync/manual/prepare", manualPrepareBody, c, s)
			checkManualResult(t, w, want, "", false, false)
			if k.reads.Load() != 0 || k.writes.Load() != 0 {
				t.Fatal("blocked gate or unavailable credentials reached provider I/O")
			}
		})
	}
}

func TestManualDifferentPlansShareWriteSerialization(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	k := &manualTestClient{}
	k.read = func(_ context.Context, n int, _ string) (*kosync.Progress, error) {
		if n == 3 {
			close(entered)
			<-release
		}
		if k.writes.Load() != 0 {
			return manualDesired(), nil
		}
		return manualBaseline(), nil
	}
	h, _, c, s := manualHandler(t, k)
	first, second := prepareManual(t, h, c, s), prepareManual(t, h, c, s)
	done := make(chan *httptest.ResponseRecorder, 2)
	go func() { done <- commitManual(h, c, s, first.Token, false) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("first plan did not reach precheck")
	}
	go func() { done <- commitManual(h, c, s, second.Token, false) }()
	close(release)
	statuses := map[int]int{}
	for i := 0; i < 2; i++ {
		select {
		case w := <-done:
			statuses[w.Code]++
		case <-time.After(3 * time.Second):
			t.Fatal("different-plan commits blocked")
		}
	}
	if statuses[200] != 1 || statuses[409] != 1 || k.writes.Load() != 1 || k.reads.Load() != 5 {
		t.Fatal("second plan must observe the first write and conflict, not race another PUT")
	}
}

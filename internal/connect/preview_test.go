package connect

import (
	"context"
	"kindlesyncer/internal/kosync"
	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
	"strings"
	"testing"
)

type previewK func(context.Context, string) (*kosync.Progress, error)

func (f previewK) ReadProgress(ctx context.Context, s string) (*kosync.Progress, error) {
	return f(ctx, s)
}

func TestPreviewExplicitReadOnly(t *testing.T) {
	for _, id := range []string{"AbCd123456", "abcdefghijklmnopqrstuvwxyz123456"} {
		h, m, _, _ := testHandler(t)
		cookie, csrf := login(t, h)
		nativeCalls, targetCalls := 0, 0
		m.mu.Lock()
		m.creds.Native = &registration.Credentials{ADPToken: "synthetic"}
		m.creds.Kosync = &kosyncCredentials{}
		m.k = previewK(func(_ context.Context, s string) (*kosync.Progress, error) {
			targetCalls++
			if s != "test_hash" {
				t.Fatal(s)
			}
			return &kosync.Progress{Document: s, Progress: "synthetic"}, nil
		})
		m.reset(&m.ks, true, "")
		m.mu.Unlock()
		m.factories.Native = func(*registration.Credentials) (NativeReader, error) {
			return nativeFunc(func(_ context.Context, s string) (*nativekindle.Progress, error) {
				nativeCalls++
				if s != id {
					t.Fatal(s)
				}
				return &nativekindle.Progress{Location: "123", LocationKind: "integer"}, nil
			}), nil
		}
		path := "/api/sync/preview"
		body := `{"native_document_id":"` + id + `","kosync_document":"test_hash"}`
		for _, invalid := range []string{`{}`, `{"native_document_id":"AbCd123456","kosync_document":"x","extra":1}`, `{"native_document_id":"AbCd123456","native_document_id":"AbCd123456","kosync_document":"x"}`, `{"native_document_id":"AbCd123456","kosync_document":"a/b"}`, `{"native_document_id":"AbCd1234567","kosync_document":"x"}`} {
			if w := request(h, "POST", path, invalid, cookie, csrf, nil); w.Code != 400 {
				t.Fatalf("invalid: %d", w.Code)
			}
		}
		if w := request(h, "POST", path, body, nil, "", nil); w.Code != 401 {
			t.Fatal(w.Code)
		}
		if w := request(h, "POST", path, body, cookie, "", nil); w.Code != 403 {
			t.Fatal(w.Code)
		}
		if w := request(h, "POST", path, body, cookie, csrf, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"eligible":false`) || !strings.Contains(w.Body.String(), `native_location_unmapped`) {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if nativeCalls != 1 || targetCalls != 1 {
			t.Fatalf("calls %d %d", nativeCalls, targetCalls)
		}
		if w := request(h, "POST", probePath, probeBody, cookie, csrf, nil); w.Code != 429 {
			t.Fatal("bucket not shared", w.Code)
		}
	}
}

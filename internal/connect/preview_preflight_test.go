package connect

import (
	"context"
	"kindlesyncer/internal/kosync"
	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
	"strings"
	"testing"
)

func TestPreviewCredentialsBeforeNativeAndSafeTargetAuth(t *testing.T) {
	h, m, _, _ := testHandler(t)
	cookie, csrf := login(t, h)
	calls := 0
	m.factories.Native = func(*registration.Credentials) (NativeReader, error) {
		calls++
		return nativeFunc(func(context.Context, string) (*nativekindle.Progress, error) {
			return &nativekindle.Progress{Location: "1"}, nil
		}), nil
	}
	body := `{"native_document_id":"AbCd123456","kosync_document":"hash"}`
	for _, withNative := range []bool{false, true} {
		if withNative {
			m.mu.Lock()
			m.creds.Native = &registration.Credentials{}
			m.mu.Unlock()
		}
		w := request(h, "POST", "/api/sync/preview", body, cookie, csrf, nil)
		if w.Code != 409 || calls != 0 {
			t.Fatalf("preflight %d %d", w.Code, calls)
		}
	}
	m.mu.Lock()
	m.creds.Kosync = &kosyncCredentials{}
	m.k = previewK(func(context.Context, string) (*kosync.Progress, error) { return nil, kosync.ErrAuthentication })
	m.reset(&m.ks, true, "")
	m.mu.Unlock()
	w := request(h, "POST", "/api/sync/preview", body, cookie, csrf, nil)
	if w.Code != 502 || !strings.Contains(w.Body.String(), "preview_target_authentication") || calls != 1 {
		t.Fatalf("%d %s %d", w.Code, w.Body, calls)
	}
}

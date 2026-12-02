package connect

import (
	"net/http"
	"strings"
	"testing"
)

func TestPreviewTLSProviderFailuresAreSafe(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		native, target, want, count int
		code                        string
	}{{"native401", 401, 0, 502, 1, "native_unauthorized"}, {"native403", 403, 0, 502, 1, "native_forbidden"}, {"target401", 0, 401, 502, 2, "preview_target_authentication"}, {"target403", 0, 403, 502, 2, "preview_target_authentication"}, {"target404", 0, 404, 502, 2, "preview_target_unavailable"}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPreviewWire(t)
			f.mu.Lock()
			f.nativeStatus = tc.native
			f.targetStatus = tc.target
			f.mu.Unlock()
			h, _, c, s := previewReal(t, f, "A")
			w := request(h, http.MethodPost, "/api/sync/preview", previewWireBody, c, s, nil)
			if w.Code != tc.want || !strings.Contains(w.Body.String(), tc.code) || strings.Contains(w.Body.String(), "private upstream details") || len(f.snapshot()) != tc.count {
				t.Fatalf("%d %s %#v", w.Code, w.Body, f.snapshot())
			}
			if w := request(h, "GET", "/api/session", "", c, "", nil); w.Code != 200 {
				t.Fatal("provider error signed out session", w.Code)
			}
		})
	}
}

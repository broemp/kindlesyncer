package connect

import (
	"context"
	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
	"strings"
	"testing"
	"time"
)

func TestNativeUpstreamAuthorizationDoesNotEndSession(t *testing.T) {
	for _, code := range []nativekindle.Code{nativekindle.Unauthorized, nativekindle.Forbidden} {
		t.Run(string(code), func(t *testing.T) {
			h, m, _, _ := testHandler(t)
			cookie, csrf := login(t, h)
			m.mu.Lock()
			m.creds.Native = &registration.Credentials{ADPToken: "synthetic"}
			m.mu.Unlock()
			m.factories.Clock = time.Now
			m.factories.Native = func(*registration.Credentials) (NativeReader, error) {
				return nativeFunc(func(context.Context, string) (*nativekindle.Progress, error) {
					return nil, &nativekindle.Error{Code: code}
				}), nil
			}
			w := request(h, "POST", probePath, probeBody, cookie, csrf, nil)
			if w.Code != 502 || !strings.Contains(w.Body.String(), "native_"+string(code)) {
				t.Fatal(w.Code, w.Body)
			}
			if w = request(h, "GET", "/api/session", "", cookie, "", nil); w.Code != 200 {
				t.Fatal("session invalidated", w.Code)
			}
		})
	}
}

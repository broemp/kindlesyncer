package connect

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
)

func TestLibraryOIDCRotationDuringRead(t *testing.T) {
	h, p, tenants := oidcFixture(t)
	cookie, csrf := completeOIDC(t, h, p, nil)
	m, _, _ := testManager(t, nil)
	m.creds.Native = &registration.Credentials{RefreshToken: "synthetic"}
	tenants["alice"].manager = m
	entered, release := make(chan struct{}), make(chan struct{})
	m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
		return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) {
			close(entered)
			<-release
			return libraryResult(), nil
		}), nil
	}
	done := make(chan int, 1)
	go func() { done <- oidcRequest(h, "POST", libraryPath, `{}`, []*http.Cookie{cookie}, csrf, nil).Code }()
	<-entered
	completeOIDC(t, h, p, cookie)
	close(release)
	if code := <-done; code != 401 {
		t.Fatal("revoked session published", code)
	}
}
func TestLibraryOIDCAuthenticationContract(t *testing.T) {
	h, _, _ := oidcFixture(t)
	for _, headers := range []map[string]string{nil, {"Authorization": "Bearer anything"}} {
		w := oidcRequest(h, "POST", libraryPath, `{}`, nil, "", headers)
		if w.Code != 401 || !strings.Contains(w.Body.String(), "native_library_session_required") {
			t.Fatal(w.Code, w.Body)
		}
	}
}

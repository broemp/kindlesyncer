package connect

import (
	"context"
	"kindlesyncer/internal/kosync"
	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
	"strings"
	"testing"
)

func TestPreviewDiscardsStalePair(t *testing.T) {
	for _, phase := range []string{"native", "target"} {
		for _, change := range []string{"native", "kosync", "logout"} {
			t.Run(phase+"/"+change, func(t *testing.T) {
				h, m, _, _ := testHandler(t)
				cookie, csrf := login(t, h)
				entered, release := make(chan struct{}), make(chan struct{})
				wait := func(p string) {
					if phase == p {
						close(entered)
						<-release
					}
				}
				m.mu.Lock()
				m.creds.Native = &registration.Credentials{}
				m.creds.Kosync = &kosyncCredentials{}
				m.k = previewK(func(context.Context, string) (*kosync.Progress, error) {
					wait("target")
					return &kosync.Progress{Progress: "private-target"}, nil
				})
				m.reset(&m.ks, true, "")
				m.mu.Unlock()
				m.factories.Native = func(*registration.Credentials) (NativeReader, error) {
					return nativeFunc(func(context.Context, string) (*nativekindle.Progress, error) {
						wait("native")
						return &nativekindle.Progress{Location: "123"}, nil
					}), nil
				}
				done := make(chan string, 1)
				go func() {
					w := request(h, "POST", "/api/sync/preview", `{"native_document_id":"AbCd123456","kosync_document":"hash"}`, cookie, csrf, nil)
					done <- w.Body.String()
				}()
				<-entered
				switch change {
				case "logout":
					request(h, "DELETE", "/api/session", "", cookie, csrf, nil)
				case "native":
					m.mu.Lock()
					m.nativeGeneration++
					m.mu.Unlock()
				case "kosync":
					m.mu.Lock()
					m.ks.generation++
					m.mu.Unlock()
				}
				close(release)
				body := <-done
				if strings.Contains(body, "private-target") || strings.Contains(body, `"source"`) {
					t.Fatal("stale preview published", body)
				}
			})
		}
	}
}

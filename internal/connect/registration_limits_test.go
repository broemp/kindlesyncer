package connect

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"kindlesyncer/internal/registration"
)

func TestRegistrationTransactionsBoundedAndReplaced(t *testing.T) {
	h, _, _, _ := testHandler(t)
	h.options.Registration = &fakeRegistration{}
	cookie, csrf := login(t, h)
	first := startRegistration(t, h, cookie, csrf)
	second := startRegistration(t, h, cookie, csrf)
	if first == second || len(h.transactions) != 1 {
		t.Fatal("transactions not replaced per session")
	}
	if _, ok := h.transactions[first]; ok {
		t.Fatal("stale transaction retained")
	}
	for len(h.transactions) < 64 {
		id, _ := randomToken()
		h.transactions[id] = registrationTransaction{transaction: &registration.Transaction{}, sessionID: "other", expires: time.Now().Add(time.Hour)}
	}
	// The initiating session may replace its own entry even at global capacity.
	startRegistration(t, h, cookie, csrf)
	other, otherCSRF := login(t, h)
	w := request(h, "POST", "/api/amazon/registration/start", `{"confirm_device_registration":true}`, other, otherCSRF, nil)
	if w.Code != 503 || len(h.transactions) != 64 {
		t.Fatal("transaction memory unbounded", w.Code, len(h.transactions))
	}
}

func TestRegistrationDisconnectDuringExchangeDiscardsSecrets(t *testing.T) {
	h, m, _, _ := testHandler(t)
	entered, release := make(chan struct{}), make(chan struct{})
	h.options.Registration = &fakeRegistration{complete: func(context.Context) (*registration.Credentials, error) {
		close(entered)
		<-release
		return &registration.Credentials{ADPToken: "secret", DevicePrivateKey: "secret", DeviceSerial: "serial"}, nil
	}}
	cookie, csrf := login(t, h)
	id := startRegistration(t, h, cookie, csrf)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"secret"}`, cookie, csrf, nil)
	}()
	<-entered
	w := request(h, "DELETE", "/api/amazon/registration", "", cookie, csrf, nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	close(release)
	w = <-done
	if w.Code != 400 || m.Status().Registration.State != "not_registered" {
		t.Fatal("disconnect resurrected native credentials", w.Code, w.Body)
	}
}

package connect

import (
	"context"
	"testing"

	"kindlesyncer/internal/config"
	"kindlesyncer/internal/registration"
)

func TestLibraryFactoryIsLazy(t *testing.T) {
	calls := 0
	m, err := NewManager(testVault(t), config.Credentials{}, Factories{Library: func(*registration.Credentials) (LibraryReader, error) { calls++; return nil, nil }})
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler("admin-secret", m, HTTPOptions{Registration: &fakeRegistration{}})
	if err != nil {
		t.Fatal(err)
	}
	c, csrf := login(t, h)
	m.Status()
	m.Poll(context.Background(), config.BookMapping{})
	id := startRegistration(t, h, c, csrf)
	w := request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"x"}`, c, csrf, nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if calls != 0 {
		t.Fatal("library factory invoked automatically")
	}
}

package connect

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"kindlesyncer/internal/registration"
)

const registrationStartLog = "event=registration_start code=registration_started http_status=200 upstream_status=0"
const registrationSavedLog = "event=registration_complete code=registration_credentials_saved http_status=200 upstream_status=0 credentials_saved=true native_progress_verified=false"

func captureRegistrationLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	writer, flags, prefix := log.Writer(), log.Flags(), log.Prefix()
	log.SetOutput(&logs)
	log.SetFlags(0)
	log.SetPrefix("")
	t.Cleanup(func() {
		log.SetOutput(writer)
		log.SetFlags(flags)
		log.SetPrefix(prefix)
	})
	return &logs
}

func assertRegistrationLogs(t *testing.T, logs *bytes.Buffer, expected ...string) {
	t.Helper()
	want := ""
	if len(expected) > 0 {
		want = strings.Join(expected, "\n") + "\n"
	}
	if logs.String() != want {
		// Do not echo unexpected output: this assertion also guards redaction.
		t.Fatal("unexpected registration log records or unsafe content")
	}
}

func assertRegistrationSavedCopy(t *testing.T, message string) {
	t.Helper()
	for _, text := range []string{"Device credentials saved.", "Manual experimental PDOC read available; automatic sync, conversion and writes are not implemented.", "Cloud Reader is separate"} {
		if !strings.Contains(message, text) {
			t.Fatal("registration copy does not explain the saved-credentials-only outcome")
		}
	}
	if strings.Contains(message, "not yet verified") {
		t.Fatal("registration copy implies a native reader already exists")
	}
}

func TestRegistrationLoggerAllowlistsAndBounds(t *testing.T) {
	logs := captureRegistrationLogs(t)
	logRegistrationOutcome(registrationComplete, registrationSecret+"\nevent=registration_complete credentials_saved=true", -1, 999)
	assertRegistrationLogs(t, logs, "event=registration_complete code=registration_failed http_status=0 upstream_status=0")
	logs.Reset()
	logRegistrationOutcome(registrationComplete, string(registration.CodeUpstreamRejected), 502, 599)
	assertRegistrationLogs(t, logs, "event=registration_complete code=registration_upstream_rejected http_status=502 upstream_status=599 upstream_reason=unknown")
	logs.Reset()
	logRegistrationOutcome(registrationComplete, string(registration.CodeUpstreamRejected), 502, 400, registration.UpstreamReason(registrationSecret+"\ninvalid_grant"))
	assertRegistrationLogs(t, logs, "event=registration_complete code=registration_upstream_rejected http_status=502 upstream_status=400 upstream_reason=unknown")
	logs.Reset()
	logRegistrationOutcome(registrationComplete, string(registration.CodeUpstreamRejected), 502, 400, "invalid_grant")
	assertRegistrationLogs(t, logs, "event=registration_complete code=registration_upstream_rejected http_status=502 upstream_status=400 upstream_reason=invalid_grant")
	logs.Reset()
	logRegistrationOutcome(registrationComplete, string(registration.CodeUpstreamRejected), 502, 400, registration.ReasonAmazonInvalidToken)
	assertRegistrationLogs(t, logs, "event=registration_complete code=registration_upstream_rejected http_status=502 upstream_status=400 upstream_reason=amazon_invalid_token")
	logs.Reset()
	logRegistrationOutcome(registrationComplete, string(registration.CodeUpstreamRejected), 502, 400, "InvalidToken")
	assertRegistrationLogs(t, logs, "event=registration_complete code=registration_upstream_rejected http_status=502 upstream_status=400 upstream_reason=unknown")
	logs.Reset()
	logRegistrationOutcome(registrationEvent(255), registrationSecret, 200, 200)
	assertRegistrationLogs(t, logs)
}

type registrationBeginFailure struct{ fakeRegistration }

func (*registrationBeginFailure) BeginForMarketplace(string) (*registration.Transaction, string, error) {
	return nil, registrationSecret, errors.New(registrationSecret)
}

func TestRegistrationStartFailureLogs(t *testing.T) {
	for _, tc := range []struct {
		name, body, code string
		status           int
		client           RegistrationClient
	}{
		{"client failure", `{"confirm_device_registration":true}`, "registration_start_failed", 503, &registrationBeginFailure{}},
		{"consent missing", `{"confirm_device_registration":false}`, "registration_consent_required", 400, &fakeRegistration{}},
		{"invalid JSON", `{"confirm_device_registration":"` + registrationSecret + `"}`, "registration_request_invalid", 400, &fakeRegistration{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureRegistrationLogs(t)
			h, _, _, _ := testHandler(t)
			h.options.Registration = tc.client
			cookie, csrf := login(t, h)
			w := request(h, "POST", "/api/amazon/registration/start", tc.body, cookie, csrf, nil)
			if w.Code != tc.status {
				t.Fatal("unexpected registration start status")
			}
			loggedStatus := tc.status
			if tc.code == "registration_request_invalid" {
				loggedStatus = 0
			}
			assertRegistrationLogs(t, logs, "event=registration_start code="+tc.code+" http_status="+strconv.Itoa(loggedStatus)+" upstream_status=0")
		})
	}
}

func TestRegistrationSessionEndLogsOneFailure(t *testing.T) {
	logs := captureRegistrationLogs(t)
	h, _, _, _ := testHandler(t)
	f := &fakeRegistration{}
	h.options.Registration = f
	cookie, csrf := login(t, h)
	id := startRegistration(t, h, cookie, csrf)
	f.complete = func(context.Context) (*registration.Credentials, error) {
		h.mu.Lock()
		delete(h.sessions, cookie.Value)
		h.mu.Unlock()
		return &registration.Credentials{ADPToken: registrationSecret, DevicePrivateKey: registrationSecret, DeviceSerial: registrationSecret}, nil
	}
	w := request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"`+registrationSecret+`"}`, cookie, csrf, nil)
	if w.Code != 400 {
		t.Fatal("ended session unexpectedly saved credentials")
	}
	assertRegistrationLogs(t, logs, registrationStartLog, "event=registration_complete code=registration_session_ended http_status=400 upstream_status=0")
}

func TestRegistrationUnknownAndInvalidRequestCompletionLogs(t *testing.T) {
	for _, invalidJSON := range []bool{false, true} {
		logs := captureRegistrationLogs(t)
		h, _, _, _ := testHandler(t)
		h.options.Registration = &fakeRegistration{err: errors.New(registrationSecret)}
		cookie, csrf := login(t, h)
		id := startRegistration(t, h, cookie, csrf)
		body := `{"transaction_id":"` + id + `","landing_url":"` + registrationSecret + `"}`
		expected := "event=registration_complete code=registration_failed http_status=502 upstream_status=0"
		if invalidJSON {
			body = `{"landing_url":` + registrationSecret
			expected = "event=registration_complete code=registration_request_invalid http_status=0 upstream_status=0"
		}
		request(h, "POST", "/api/amazon/registration/complete", body, cookie, csrf, nil)
		assertRegistrationLogs(t, logs, registrationStartLog, expected)
	}
}

func TestRegistrationStorageDeleteLogs(t *testing.T) {
	for _, failed := range []bool{false, true} {
		logs := captureRegistrationLogs(t)
		h, m, _, _ := testHandler(t)
		h.options.Registration = &fakeRegistration{}
		cookie, csrf := login(t, h)
		if failed {
			m.vault.path = t.TempDir() // Atomic file replacement of a directory fails.
		}
		w := request(h, "DELETE", "/api/amazon/registration", "", cookie, csrf, nil)
		if failed {
			if w.Code != 503 {
				t.Fatal("storage deletion failure status changed")
			}
			assertRegistrationLogs(t, logs, "event=registration_delete code=registration_storage_failed http_status=503 upstream_status=0")
		} else {
			if w.Code != 200 {
				t.Fatal("local deletion failed")
			}
			assertRegistrationLogs(t, logs, "event=registration_delete code=registration_credentials_deleted http_status=200 upstream_status=0")
			if _, err := os.Stat(m.vault.path); err != nil {
				t.Fatal("local deletion did not persist")
			}
		}
	}
}

func TestRegistrationStorageKeyUnavailableCompletionLog(t *testing.T) {
	logs := captureRegistrationLogs(t)
	h, m, _, _ := testHandler(t)
	f := &fakeRegistration{}
	h.options.Registration = f
	cookie, csrf := login(t, h)
	id := startRegistration(t, h, cookie, csrf)
	f.complete = func(context.Context) (*registration.Credentials, error) {
		m.vault.aead = nil
		return &registration.Credentials{ADPToken: registrationSecret, DevicePrivateKey: registrationSecret, DeviceSerial: registrationSecret}, nil
	}
	w := request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"`+registrationSecret+`"}`, cookie, csrf, nil)
	if w.Code != 503 || m.creds.Native != nil {
		t.Fatal("unavailable storage key did not prevent persistence")
	}
	assertRegistrationLogs(t, logs, registrationStartLog, "event=registration_complete code=registration_storage_key_unavailable http_status=503 upstream_status=0")
}

func TestRegistrationRouterRejectsUnsupportedWithoutLogs(t *testing.T) {
	logs := captureRegistrationLogs(t)
	h, _, _, _ := testHandler(t)
	h.options.Registration = &fakeRegistration{}
	cookie, csrf := login(t, h)
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/amazon/registration/start", 405},
		{"POST", "/api/amazon/registration/unknown", 404},
		{"POST", "/api/amazon/registration", 405},
		{"DELETE", "/api/amazon/registration/complete", 405},
	} {
		w := request(h, tc.method, tc.path, "", cookie, csrf, nil)
		if w.Code != tc.status {
			t.Fatal("unsupported registration route was not rejected before the handler")
		}
	}
	assertRegistrationLogs(t, logs)
}

func TestRegistrationStoredStatusCopyAndNoPollLogging(t *testing.T) {
	logs := captureRegistrationLogs(t)
	h, m, _, _ := testHandler(t)
	if !strings.Contains(m.Status().Registration.Message, "Manual experimental PDOC read available; automatic sync, conversion and writes are not implemented.") {
		t.Fatal("unregistered status implies an implemented native reader")
	}
	h.options.Registration = &fakeRegistration{}
	cookie, csrf := login(t, h)
	id := startRegistration(t, h, cookie, csrf)
	w := request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"`+registrationSecret+`"}`, cookie, csrf, nil)
	if w.Code != http.StatusOK {
		t.Fatal("synthetic successful registration failed")
	}
	assertRegistrationSavedCopy(t, w.Body.String())
	assertRegistrationSavedCopy(t, m.Status().Registration.Message)
	for range 3 {
		request(h, "GET", "/api/connections", "", cookie, "", nil)
		request(h, "GET", "/api/session", "", cookie, "", nil)
	}
	assertRegistrationLogs(t, logs, registrationStartLog, registrationSavedLog)
}

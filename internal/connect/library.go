package connect

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"kindlesyncer/internal/nativekindle"
)

var errLibraryRawUnavailable = errors.New("raw library capture unavailable")

func (m *Manager) readLibrary(ctx context.Context, rawConsent bool) (*nativekindle.LibraryResult, uint64, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	m.mu.Lock()
	if m.creds.Native == nil {
		m.mu.Unlock()
		return nil, 0, errNativeMissing
	}
	if m.creds.Native.RefreshToken == "" {
		m.mu.Unlock()
		return nil, 0, &nativekindle.LibraryError{Code: nativekindle.LibraryMissingRefreshToken}
	}
	if rawConsent && (m.factories.LibraryRaw == nil || !m.factories.LibraryRaw.Active()) {
		generation := m.nativeGeneration
		m.mu.Unlock()
		return nil, generation, errLibraryRawUnavailable
	}
	if m.nativeBusy || m.factories.Clock().Before(m.libraryUntil) {
		m.mu.Unlock()
		return nil, 0, errNativeLimited
	}
	c := *m.creds.Native
	generation := m.nativeGeneration
	m.nativeBusy = true
	m.libraryUntil = m.factories.Clock().Add(time.Minute)
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.nativeBusy = false; m.mu.Unlock() }()
	if m.factories.Gate != nil {
		if err := acquire(ctx, m.factories.Gate); err != nil {
			return nil, generation, err
		}
		defer func() { <-m.factories.Gate }()
	}
	if err := ctx.Err(); err != nil {
		return nil, generation, err
	}
	reader, err := m.factories.Library(&c)
	if err != nil {
		var e *nativekindle.LibraryError
		if errors.As(err, &e) && e != nil {
			return nil, generation, &nativekindle.LibraryError{Code: e.Code}
		}
		return nil, generation, err
	}
	if err := ctx.Err(); err != nil {
		return nil, generation, err
	}
	if reader == nil {
		return nil, generation, errors.New("unavailable")
	}
	if rawConsent {
		if m.factories.LibraryRaw == nil || !m.factories.LibraryRaw.Active() {
			return nil, generation, errLibraryRawUnavailable
		}
		ctx = m.factories.LibraryRaw.WithConsent(ctx)
	}
	result, err := reader.ReadLibrary(ctx)
	if ctx.Err() != nil {
		return nil, generation, ctx.Err()
	}
	return result, generation, err
}

func libraryFailure(w http.ResponseWriter, status int, code, message string) {
	send(w, status, map[string]string{"error": message, "code": "native_library_" + code})
}
func (h *Handler) nativeLibrary(w http.ResponseWriter, r *http.Request, id string, bearer bool) {
	if bearer || id == "" {
		libraryFailure(w, 401, "session_required", "Browser session required.")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		libraryFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	d := json.NewDecoder(r.Body)
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		libraryFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	rawConsent := false
	if d.More() {
		key, keyErr := d.Token()
		value, valueErr := d.Token()
		b, validBool := value.(bool)
		if keyErr != nil || valueErr != nil || key != "debug_raw" || !validBool || d.More() {
			libraryFailure(w, 400, "invalid_request", "Invalid request.")
			return
		}
		rawConsent = b
	}
	t, err = d.Token()
	if err != nil || t != json.Delim('}') {
		libraryFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	if _, err = d.Token(); err != io.EOF {
		libraryFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	result, generation, err := h.manager.readLibrary(r.Context(), rawConsent)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cleanupLocked(h.options.Clock())
	if _, ok := h.sessions[id]; !ok {
		libraryFailure(w, 401, "session_ended", "Session ended.")
		return
	}
	h.manager.mu.Lock()
	defer h.manager.mu.Unlock()
	if generation != h.manager.nativeGeneration && !errors.Is(err, errNativeMissing) && !errors.Is(err, errNativeLimited) {
		var e *nativekindle.LibraryError
		if !errors.As(err, &e) || e.Code != nativekindle.LibraryMissingRefreshToken {
			err = errNativeStale
		}
	}
	if err != nil || result == nil {
		libraryPublicError(w, err)
		return
	}
	send(w, 200, result)
}
func libraryPublicError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errLibraryRawUnavailable):
		libraryFailure(w, 409, "raw_capture_unavailable", "Temporary raw capture is unavailable.")
		return
	case errors.Is(err, errNativeMissing):
		libraryFailure(w, 409, "not_registered", "Native credentials are not registered.")
		return
	case errors.Is(err, errNativeLimited):
		libraryFailure(w, 429, "rate_limited", "Library read temporarily limited.")
		return
	case errors.Is(err, errNativeStale):
		libraryFailure(w, 409, "credentials_changed", "Native credentials changed.")
		return
	}
	var e *nativekindle.LibraryError
	if errors.As(err, &e) && e != nil {
		providerFailure := func(status int, message string) {
			body := map[string]string{"error": message, "code": "native_library_" + string(e.Code)}
			if e.DiagnosticStage.Valid() {
				body["diagnostic_stage"] = string(e.DiagnosticStage)
			}
			if reason := e.CatalogReason(); reason != "" {
				body["diagnostic_reason"] = string(reason)
			}
			send(w, status, body)
		}
		switch e.Code {
		case nativekindle.LibraryMissingRefreshToken:
			libraryFailure(w, 409, string(e.Code), "Library capability unavailable for these credentials.")
			return
		case nativekindle.LibraryRateLimited:
			providerFailure(429, "Library read temporarily limited.")
			return
		case nativekindle.LibraryInvalidCredentials, nativekindle.LibraryUnauthorized, nativekindle.LibraryForbidden, nativekindle.LibraryRedirectRejected, nativekindle.LibraryChallenge, nativekindle.LibraryUnsupportedResponse, nativekindle.LibraryUnavailable:
			providerFailure(502, "Library read failed.")
			return
		}
	}
	libraryFailure(w, 502, "unavailable", "Library read failed.")
}

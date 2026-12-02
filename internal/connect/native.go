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

var errNativeMissing = errors.New("not registered")
var errNativeLimited = errors.New("limited")
var errNativeStale = errors.New("stale")

// readNative snapshots only this manager's credentials and never holds its lock during I/O.
func (m *Manager) readNative(ctx context.Context, asin string) (*nativekindle.Progress, uint64, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	m.mu.Lock()
	if m.creds.Native == nil {
		m.mu.Unlock()
		return nil, 0, errNativeMissing
	}
	if m.nativeBusy || m.factories.Clock().Before(m.nativeUntil) {
		m.mu.Unlock()
		return nil, 0, errNativeLimited
	}
	c := *m.creds.Native
	generation := m.nativeGeneration
	m.nativeBusy = true
	m.nativeUntil = m.factories.Clock().Add(time.Minute)
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.nativeBusy = false; m.mu.Unlock() }()
	if m.factories.Gate != nil {
		if err := acquire(ctx, m.factories.Gate); err != nil {
			return nil, generation, err
		}
		defer func() { <-m.factories.Gate }()
	}
	reader, err := m.factories.Native(&c)
	if err == nil && reader != nil {
		var p *nativekindle.Progress
		p, err = reader.ReadProgress(ctx, asin)
		if ctx.Err() != nil {
			return nil, generation, ctx.Err()
		}
		return p, generation, err
	}
	if err == nil {
		err = errors.New("unavailable")
	}
	return nil, generation, err
}

func nativeFailure(w http.ResponseWriter, status int, code, message string) {
	send(w, status, map[string]string{"error": message, "code": "native_" + code})
}

func (h *Handler) nativeProgress(w http.ResponseWriter, r *http.Request, id string, bearer bool) {
	if bearer || id == "" {
		nativeFailure(w, 401, "session_required", "Browser session required.")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		nativeFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	d := json.NewDecoder(r.Body)
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		nativeFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	asin := ""
	seen := false
	for d.More() {
		key, e := d.Token()
		if e != nil || key != "asin" || seen {
			nativeFailure(w, 400, "invalid_request", "Invalid request.")
			return
		}
		seen = true
		if d.Decode(&asin) != nil {
			nativeFailure(w, 400, "invalid_request", "Invalid request.")
			return
		}
	}
	t, err = d.Token()
	if err != nil || t != json.Delim('}') {
		nativeFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	if _, err = d.Token(); err != io.EOF || !seen || !nativeProbeIDRE.MatchString(asin) {
		nativeFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	p, generation, err := h.manager.readNative(r.Context(), asin)
	// Serialize final authorization and generation check with logout and credential changes.
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cleanupLocked(h.options.Clock())
	if _, ok := h.sessions[id]; !ok {
		nativeFailure(w, 401, "session_ended", "Session ended.")
		return
	}
	h.manager.mu.Lock()
	defer h.manager.mu.Unlock()
	if generation != h.manager.nativeGeneration && !errors.Is(err, errNativeMissing) && !errors.Is(err, errNativeLimited) {
		err = errNativeStale
	}
	if err != nil || p == nil {
		nativeError(w, err)
		return
	}
	send(w, 200, p)
}

func nativeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errNativeMissing):
		nativeFailure(w, 409, "not_registered", "Native credentials are not registered.")
		return
	case errors.Is(err, errNativeLimited):
		nativeFailure(w, 429, "rate_limited", "Native read temporarily limited.")
		return
	case errors.Is(err, errNativeStale):
		nativeFailure(w, 409, "credentials_changed", "Native credentials changed.")
		return
	}
	var e *nativekindle.Error
	if errors.As(err, &e) {
		switch e.Code {
		case nativekindle.InvalidASIN:
			nativeFailure(w, 400, string(e.Code), "Invalid ASIN.")
			return
		case nativekindle.InvalidCredentials, nativekindle.Unauthorized, nativekindle.Forbidden, nativekindle.RateLimited, nativekindle.RedirectRejected, nativekindle.Unavailable, nativekindle.UnsupportedResponse, nativekindle.NoProgress, nativekindle.AmbiguousProgress:
			status := 502
			if e.Code == nativekindle.RateLimited {
				status = 429
			}
			nativeFailure(w, status, string(e.Code), "Native read failed.")
			return
		}
	}
	nativeFailure(w, 503, "unavailable", "Native read unavailable.")
}

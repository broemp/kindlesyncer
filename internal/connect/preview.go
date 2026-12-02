package connect

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"time"

	"kindlesyncer/internal/kosync"
	"kindlesyncer/internal/nativekindle"
)

var previewDocumentRE = regexp.MustCompile(`^[A-Za-z0-9_]{1,512}$`)

type previewReason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func previewFailure(w http.ResponseWriter, status int, code, message string) {
	send(w, status, map[string]string{"code": "preview_" + code, "error": message})
}

func (h *Handler) syncPreview(w http.ResponseWriter, r *http.Request, id string, bearer bool) {
	if bearer || id == "" {
		previewFailure(w, 401, "session_required", "Browser session required.")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		previewFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	d := json.NewDecoder(r.Body)
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		previewFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	values := map[string]string{}
	for d.More() {
		key, e := d.Token()
		k, ok := key.(string)
		if e != nil || !ok || (k != "native_document_id" && k != "kosync_document") {
			previewFailure(w, 400, "invalid_request", "Invalid request.")
			return
		}
		if _, exists := values[k]; exists {
			previewFailure(w, 400, "invalid_request", "Invalid request.")
			return
		}
		var value string
		if d.Decode(&value) != nil {
			previewFailure(w, 400, "invalid_request", "Invalid request.")
			return
		}
		values[k] = value
	}
	t, err = d.Token()
	if err != nil || t != json.Delim('}') {
		previewFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	if _, err = d.Token(); err != io.EOF || len(values) != 2 || !nativeProbeIDRE.MatchString(values["native_document_id"]) || !previewDocumentRE.MatchString(values["kosync_document"]) {
		previewFailure(w, 400, "invalid_request", "Invalid request.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	m := h.manager
	if err = acquire(ctx, m.kgate); err != nil {
		previewFailure(w, 429, "rate_limited", "Preview temporarily unavailable.")
		return
	}
	defer func() { <-m.kgate }()
	// Hold the session and manager locks together while taking the complete snapshot.
	h.mu.Lock()
	h.cleanupLocked(h.options.Clock())
	_, sessionOK := h.sessions[id]
	m.mu.Lock()
	if !sessionOK {
		m.mu.Unlock()
		h.mu.Unlock()
		previewFailure(w, 401, "session_ended", "Session ended.")
		return
	}
	if m.creds.Native == nil || m.creds.Kosync == nil || m.k == nil || !allowed(m.ks, m.factories.Clock()) {
		m.mu.Unlock()
		h.mu.Unlock()
		previewFailure(w, 409, "credentials_unavailable", "Both provider connections must be available.")
		return
	}
	if m.nativeBusy || m.factories.Clock().Before(m.nativeUntil) {
		m.mu.Unlock()
		h.mu.Unlock()
		previewFailure(w, 429, "rate_limited", "Native read temporarily limited.")
		return
	}
	native := *m.creds.Native
	k := m.k
	ng, kg := m.nativeGeneration, m.ks.generation
	m.nativeBusy = true
	m.nativeUntil = m.factories.Clock().Add(time.Minute)
	m.mu.Unlock()
	h.mu.Unlock()
	defer func() { m.mu.Lock(); m.nativeBusy = false; m.mu.Unlock() }()
	call := func(f func(context.Context) error) error {
		readCtx, readCancel := context.WithTimeout(ctx, 10*time.Second)
		defer readCancel()
		if m.factories.Gate != nil {
			if e := acquire(readCtx, m.factories.Gate); e != nil {
				return e
			}
			defer func() { <-m.factories.Gate }()
		}
		err := f(readCtx)
		if readCtx.Err() != nil {
			return readCtx.Err()
		}
		return err
	}
	var sourceErr error
	var source *nativekindle.Progress
	sourceErr = call(func(readCtx context.Context) error {
		reader, e := m.factories.Native(&native)
		if e != nil {
			return e
		}
		if reader == nil {
			return ErrUnavailable
		}
		p, e := reader.ReadProgress(readCtx, values["native_document_id"])
		source = p
		return e
	})
	var target *kosync.Progress
	var targetErr error
	if sourceErr == nil && ctx.Err() == nil {
		targetErr = call(func(readCtx context.Context) error {
			var e error
			target, e = k.ReadProgress(readCtx, values["kosync_document"])
			return e
		})
		if !errors.Is(targetErr, context.Canceled) && !errors.Is(targetErr, context.DeadlineExceeded) {
			m.mu.Lock()
			m.record(&m.ks, kg, targetErr, false)
			m.mu.Unlock()
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cleanupLocked(h.options.Clock())
	_, sessionOK = h.sessions[id]
	m.mu.Lock()
	defer m.mu.Unlock()
	if !sessionOK {
		previewFailure(w, 401, "session_ended", "Session ended.")
		return
	}
	if ng != m.nativeGeneration || kg != m.ks.generation {
		previewFailure(w, 409, "credentials_changed", "Provider credentials changed.")
		return
	}
	if ctx.Err() != nil {
		previewFailure(w, 503, "unavailable", "Preview unavailable.")
		return
	}
	if sourceErr != nil {
		nativeError(w, sourceErr)
		return
	}
	if targetErr != nil {
		if errors.Is(targetErr, kosync.ErrAuthentication) {
			previewFailure(w, 502, "target_authentication", "KOSync read failed.")
		} else {
			previewFailure(w, 502, "target_unavailable", "KOSync read failed.")
		}
		return
	}
	if source == nil {
		previewFailure(w, 502, "source_unavailable", "Native read failed.")
		return
	}
	send(w, 200, map[string]any{"mode": "manual", "direction": "kindle_to_kosync", "eligible": false, "writes_enabled": false, "blocked_reasons": []previewReason{{"native_location_unmapped", "The native location has no verified KOReader position mapping."}, {"pairing_unverified", "The identifiers have not been verified to represent the same book and edition."}}, "source": source, "target": target, "observed_at": m.factories.Clock().UTC().Format(time.RFC3339Nano)})
}

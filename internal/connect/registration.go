package connect

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"kindlesyncer/internal/registration"
)

type RegistrationClient interface {
	BeginForMarketplace(string) (*registration.Transaction, string, error)
	Complete(context.Context, *registration.Transaction, string) (*registration.Credentials, error)
}

func defaultRegistrationClient() RegistrationClient { return registration.New(nil) }

type registrationTransaction struct {
	transaction *registration.Transaction
	sessionID   string
	expires     time.Time
}

func (h *Handler) revokeTransactionsLocked(sessionID string) {
	for id, t := range h.transactions {
		if t.sessionID == sessionID {
			delete(h.transactions, id)
		}
	}
}
func (m *Manager) saveNative(native *registration.Credentials) error {
	if native == nil || native.ADPToken == "" || native.DevicePrivateKey == "" || native.DeviceSerial == "" {
		return errors.New("invalid registration result")
	}
	copy, err := normalizedNative(native)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.creds
	c.Native = copy
	if err := m.vault.save(c); err != nil {
		return err
	}
	m.creds = c
	m.nativeGeneration++
	return nil
}
func (h *Handler) registration(w http.ResponseWriter, r *http.Request, sessionID string, bearer bool) {
	outcome := &registrationOutcome{event: registrationStart, code: "registration_request_invalid"}
	if r.Method == "DELETE" {
		outcome.event = registrationDelete
	} else if r.URL.Path == "/api/amazon/registration/complete" {
		outcome.event = registrationComplete
	}
	defer func() {
		logRegistrationOutcome(outcome.event, outcome.code, outcome.status, outcome.upstream, outcome.reason)
	}()
	failure := func(status int, code, message string) {
		outcome.code, outcome.status = code, status
		registrationFailure(w, status, code, message)
	}
	if r.Method == "DELETE" {
		h.mu.Lock()
		defer h.mu.Unlock()
		// Also invalidate in-flight exchanges: each completion checks its original
		// session generation before it is allowed to persist any credentials.
		h.registrationEpoch++
		clear(h.transactions)
		if err := h.manager.Disconnect("registration"); err != nil {
			outcome.code = registrationStorageError(w, err, false)
			outcome.status = 503
			return
		}
		outcome.code, outcome.status = "registration_credentials_deleted", 200
		send(w, 200, map[string]string{"state": "not_registered", "message": "Local native credentials deleted. Use Amazon account device management to revoke the remote device; it has not been deregistered."})
		return
	}
	if bearer || sessionID == "" {
		failure(401, "registration_browser_session_required", "Browser session required for registration.")
		return
	}
	if h.manager.vault.aead == nil {
		failure(503, "registration_storage_key_unavailable", ErrKeyUnavailable.Error())
		return
	}
	switch r.URL.Path {
	case "/api/amazon/registration/start":
		var b struct {
			Confirm     bool   `json:"confirm_device_registration"`
			Marketplace string `json:"marketplace"`
		}
		if !decode(w, r, &b) {
			return
		}
		if !b.Confirm {
			failure(400, "registration_consent_required", "Explicit device registration consent required.")
			return
		}
		marketplace, err := registration.ParseMarketplace(b.Marketplace)
		if err != nil {
			diagnostic := registration.PublicError(err)
			failure(diagnostic.HTTPStatus(), string(diagnostic.Code()), diagnostic.PublicMessage())
			return
		}
		tx, url, err := h.options.Registration.BeginForMarketplace(string(marketplace))
		if err != nil || tx == nil {
			failure(503, "registration_start_failed", "Unable to start experimental registration. Try starting again.")
			return
		}
		id, err := randomToken()
		if err != nil {
			failure(503, "registration_start_failed", "Unable to start experimental registration. Try starting again.")
			return
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		now := h.options.Clock()
		h.cleanupLocked(now)
		if _, ok := h.sessions[sessionID]; !ok {
			failure(401, "registration_session_expired", "Session expired. Sign in again before starting registration.")
			return
		}
		h.revokeTransactionsLocked(sessionID)
		if len(h.transactions) >= 64 {
			failure(503, "registration_capacity_reached", "Registration capacity reached. Wait for pending transactions to expire before starting again.")
			return
		}
		h.transactions[id] = registrationTransaction{tx, sessionID, now.Add(10 * time.Minute)}
		outcome.code, outcome.status = "registration_started", 200
		send(w, 200, map[string]any{"transaction_id": id, "login_url": url, "expires_in": 600, "marketplace": marketplace})
	case "/api/amazon/registration/complete":
		var b struct {
			ID         string `json:"transaction_id"`
			LandingURL string `json:"landing_url"`
		}
		if !decode(w, r, &b) {
			return
		}
		h.mu.Lock()
		now := h.options.Clock()
		h.cleanupLocked(now)
		tx, ok := h.transactions[b.ID]
		if !ok || tx.sessionID != sessionID {
			h.mu.Unlock()
			failure(400, "registration_transaction_invalid", "Registration transaction invalid or expired. Begin again to retry with a new sign-in.")
			return
		}
		delete(h.transactions, b.ID)
		epoch := h.registrationEpoch
		h.mu.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		native, err := h.options.Registration.Complete(ctx, tx.transaction, b.LandingURL)
		b.LandingURL = ""
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil || native == nil {
			diagnostic := registration.PublicError(err)
			outcome.upstream = diagnostic.UpstreamHTTPStatus()
			outcome.reason = diagnostic.UpstreamReason()
			failure(diagnostic.HTTPStatus(), string(diagnostic.Code()), diagnostic.PublicMessage())
			return
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		h.cleanupLocked(h.options.Clock())
		if _, ok := h.sessions[sessionID]; !ok || epoch != h.registrationEpoch {
			failure(400, "registration_session_ended", "Registration session ended; credentials were not saved. A remote device may already have been registered; check Amazon account device management before retrying. Begin again with a new sign-in.")
			return
		}
		if err = h.manager.saveNative(native); err != nil {
			outcome.code = registrationStorageError(w, err, true)
			outcome.status = 503
			return
		}
		outcome.code, outcome.status = "registration_credentials_saved", 200
		send(w, 200, map[string]string{"state": "registered_unverified", "message": "Device credentials saved. Manual experimental PDOC read available; automatic sync, conversion and writes are not implemented. Cloud Reader is separate and is not connected by registration."})
	}
}
func registrationFailure(w http.ResponseWriter, status int, code, message string) {
	send(w, status, map[string]string{"error": message, "code": code})
}

func registrationStorageError(w http.ResponseWriter, err error, consumed bool) string {
	guidance := " Restore credential storage before retrying."
	if consumed {
		guidance = " A remote device may already have been registered; check Amazon account device management before retrying. Begin again with a new sign-in after restoring credential storage."
	}
	if errors.Is(err, ErrKeyUnavailable) {
		registrationFailure(w, 503, "registration_storage_key_unavailable", ErrKeyUnavailable.Error()+guidance)
		return "registration_storage_key_unavailable"
	}
	registrationFailure(w, 503, "registration_storage_failed", "Unable to store native credentials locally."+guidance)
	return "registration_storage_failed"
}

type registrationEvent uint8

const (
	registrationStart registrationEvent = iota
	registrationComplete
	registrationDelete
)

// Bodies and request metadata never enter this record. Common JSON decoding
// failures retain registration_request_invalid and an unknown (zero) log status;
// the decoder and original ResponseWriter keep their existing HTTP behavior.
type registrationOutcome struct {
	event            registrationEvent
	code             string
	status, upstream int
	reason           registration.UpstreamReason
}

// Keep this boundary closed even if a future caller supplies an unsafe category.
// No errors, messages, identifiers, URLs or credentials are accepted by it.
func logRegistrationOutcome(event registrationEvent, code string, status, upstream int, reasons ...registration.UpstreamReason) {
	var name string
	switch event {
	case registrationStart:
		name = "registration_start"
	case registrationComplete:
		name = "registration_complete"
	case registrationDelete:
		name = "registration_delete"
	default:
		return
	}
	switch code {
	case "registration_started", "registration_credentials_saved", "registration_credentials_deleted",
		"registration_request_invalid", "registration_browser_session_required", "registration_storage_key_unavailable",
		"registration_consent_required", "registration_start_failed", "registration_session_expired",
		"registration_capacity_reached", "registration_session_ended", "registration_storage_failed",
		string(registration.CodeFailed), string(registration.CodeInternal), string(registration.CodeInvalidTransaction),
		string(registration.CodeInvalidLandingURL), string(registration.CodeWrongHost), string(registration.CodeUnsupportedMarketplace), string(registration.CodeMarketplaceMismatch),
		string(registration.CodeWrongPath), string(registration.CodeMissingCode), string(registration.CodeDuplicateParameter),
		string(registration.CodeTimeout), string(registration.CodeCanceled), string(registration.CodeNetwork),
		string(registration.CodeRedirect), string(registration.CodeUpstreamRejected), string(registration.CodeMalformedResponse),
		string(registration.CodeOversizedResponse), string(registration.CodeAmazonError),
		string(registration.CodeMissingCredentials), string(registration.CodeInvalidPrivateKey):
	default:
		code = string(registration.CodeFailed)
	}
	if status < 100 || status > 599 {
		status = 0
	}
	if upstream < 100 || upstream > 599 {
		upstream = 0
	}
	if event == registrationComplete && code == "registration_credentials_saved" && status == http.StatusOK {
		log.Printf("event=registration_complete code=registration_credentials_saved http_status=200 upstream_status=%d credentials_saved=true native_progress_verified=false", upstream)
		return
	}
	if event == registrationComplete && code == string(registration.CodeUpstreamRejected) && upstream != 0 {
		reason := registration.ReasonUnknown
		if len(reasons) > 0 {
			switch reasons[0] {
			case "invalid_grant", "invalid_client", "invalid_request", "invalid_scope", "unauthorized_client", "unsupported_grant_type", "access_denied", registration.ReasonAmazonInvalidToken:
				reason = reasons[0]
			}
		}
		log.Printf("event=%s code=%s http_status=%d upstream_status=%d upstream_reason=%s", name, code, status, upstream, reason)
		return
	}
	log.Printf("event=%s code=%s http_status=%d upstream_status=%d", name, code, status, upstream)
}

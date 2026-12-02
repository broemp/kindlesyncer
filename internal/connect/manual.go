package connect

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"kindlesyncer/internal/kosync"
)

const manualSource = "USER_CONFIRMED_LOCAL_POSITION"
const manualUnknownWarning = "A write may have applied. Review the target before preparing another write; do not retry blindly."
const manualPositionWarning = "User-supplied local position: account/book pairing and locator validity are not verified. A server observation does not prove a device pulled or navigated to this position."
const manualInitializeWarning = "Missing progress may also mean a missing library book. Confirm the intended account/book and matching library file before allowing initialization."

var manualDocumentRE = regexp.MustCompile(`^[A-Za-z0-9_]{1,256}$`)
var errManualSession = errors.New("manual session ended")
var errManualGeneration = errors.New("manual credentials changed")

type manualWriter interface {
	KosyncReader
	WriteProgress(context.Context, string, string, float64) (*kosync.WriteResult, error)
}

type manualPosition struct {
	Document   string  `json:"document"`
	Progress   string  `json:"progress"`
	Percentage float64 `json:"percentage"`
}

type manualSnapshot struct {
	// Distinguish reference-server 200 {} from an HTTP 404. Neither is proof
	// of book identity; initialization requires explicit consent for both.
	kind string // present, empty, not_found
	p    *kosync.Progress
}

type manualPlan struct {
	owner [32]byte
	// Every production KOSync client/credential replacement increments this
	// generation under Manager.mu. Keep the captured client for reconciliation.
	generation uint64
	expires    time.Time
	client     manualWriter
	desired    manualPosition
	before     manualSnapshot
}

// manualObject is endpoint-local: reject unknown/duplicate decoded keys, invalid
// UTF-8, and trailing data without changing any existing API's JSON decoder.
func manualObject(w http.ResponseWriter, r *http.Request, allowed ...string) (map[string]json.RawMessage, bool) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		manualFailure(w, 400, "invalid_request", false)
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	body, err := io.ReadAll(r.Body)
	if err != nil || !utf8.Valid(body) {
		manualFailure(w, 400, "invalid_request", false)
		return nil, false
	}
	d := json.NewDecoder(bytes.NewReader(body))
	if token, e := d.Token(); e != nil || token != json.Delim('{') {
		manualFailure(w, 400, "invalid_request", false)
		return nil, false
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		token, e := d.Token()
		key, stringKey := token.(string)
		known := false
		for _, a := range allowed {
			known = known || key == a
		}
		_, duplicate := fields[key]
		var value json.RawMessage
		if e != nil || !stringKey || !known || duplicate || d.Decode(&value) != nil {
			manualFailure(w, 400, "invalid_request", false)
			return nil, false
		}
		fields[key] = value
	}
	if token, e := d.Token(); e != nil || token != json.Delim('}') {
		manualFailure(w, 400, "invalid_request", false)
		return nil, false
	}
	if _, e := d.Token(); e != io.EOF {
		manualFailure(w, 400, "invalid_request", false)
		return nil, false
	}
	return fields, true
}

func manualFailure(w http.ResponseWriter, status int, code string, attempted bool) {
	warnings := []string{}
	if attempted {
		warnings = append(warnings, manualUnknownWarning)
	}
	send(w, status, map[string]any{"code": "manual_" + code, "error": "Manual operation could not complete safely.", "write_attempted": attempted, "readback_verified": false, "warnings": warnings})
}

func (m *Manager) cleanManualPlansLocked() {
	for key, p := range m.manualPlans {
		if !m.factories.Clock().Before(p.expires) || p.generation != m.ks.generation {
			delete(m.manualPlans, key)
		}
	}
}

// Lock order is always Handler then Manager, matching the existing previews.
func (h *Handler) manualBoundaryLocked(ctx context.Context, id string, generation uint64) error {
	h.cleanupLocked(h.options.Clock())
	if _, ok := h.sessions[id]; !ok {
		return errManualSession
	}
	if generation != h.manager.ks.generation {
		return errManualGeneration
	}
	return ctx.Err()
}

func (h *Handler) manualFence(ctx context.Context, id string, generation uint64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.manager.mu.Lock()
	defer h.manager.mu.Unlock()
	return h.manualBoundaryLocked(ctx, id, generation)
}

func manualBoundaryFailure(w http.ResponseWriter, err error, attempted bool) {
	switch {
	case errors.Is(err, errManualSession):
		manualFailure(w, 401, "session_ended", attempted)
	case errors.Is(err, errManualGeneration):
		manualFailure(w, 409, "credentials_changed", attempted)
	default:
		manualFailure(w, 503, "unavailable", attempted)
	}
}

func (h *Handler) manualIO(ctx context.Context, id string, generation uint64, call func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if gate := h.manager.factories.Gate; gate != nil {
		if err := acquire(ctx, gate); err != nil {
			return err
		}
		defer func() { <-gate }()
	}
	// Recheck after waiting for the aggregate gate and before each call. A
	// logout/cancellation cannot unsend an operation already in flight.
	if err := h.manualFence(ctx, id, generation); err != nil {
		return err
	}
	err := call(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func manualRead(ctx context.Context, k manualWriter, document string) (manualSnapshot, error) {
	p, err := k.ReadProgress(ctx, document)
	if errors.Is(err, kosync.ErrNotFound) {
		return manualSnapshot{kind: "not_found"}, nil
	}
	if err != nil {
		return manualSnapshot{}, err
	}
	if p == nil {
		return manualSnapshot{kind: "empty"}, nil
	}
	// Copy the observation, including pointer fields, into the private plan.
	copy := *p
	if p.Device != nil {
		x := *p.Device
		copy.Device = &x
	}
	if p.DeviceID != nil {
		x := *p.DeviceID
		copy.DeviceID = &x
	}
	if p.Timestamp != nil {
		x := *p.Timestamp
		copy.Timestamp = &x
	}
	return manualSnapshot{kind: "present", p: &copy}, nil
}

func sameManualPointer[T comparable](a, b *T) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func sameManualSnapshot(a, b manualSnapshot) bool {
	if a.kind != b.kind {
		return false
	}
	if a.kind != "present" {
		return true
	}
	x, y := a.p, b.p
	return x.Document == y.Document && x.Progress == y.Progress && math.Abs(x.Percentage-y.Percentage) <= 1e-6 && sameManualPointer(x.Device, y.Device) && sameManualPointer(x.DeviceID, y.DeviceID) && sameManualPointer(x.Timestamp, y.Timestamp)
}

func matchesManualPosition(s manualSnapshot, p manualPosition) bool {
	return s.kind == "present" && s.p.Document == p.Document && s.p.Progress == p.Progress && math.Abs(s.p.Percentage-p.Percentage) <= 1e-6
}

func (h *Handler) manualPublish(w http.ResponseWriter, ctx context.Context, id string, generation uint64, attempted bool, publish func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.manager.mu.Lock()
	defer h.manager.mu.Unlock()
	if err := h.manualBoundaryLocked(ctx, id, generation); err != nil {
		manualBoundaryFailure(w, err, attempted)
		return
	}
	publish()
}

func manualTargetFailure(w http.ResponseWriter, err error) {
	code := "target_unavailable"
	if errors.Is(err, kosync.ErrAuthentication) {
		code = "target_authentication"
	}
	manualFailure(w, 502, code, false)
}

func (h *Handler) manualPrepare(w http.ResponseWriter, r *http.Request, id string, bearer bool) {
	if bearer || id == "" {
		manualFailure(w, 401, "session_required", false)
		return
	}
	fields, ok := manualObject(w, r, "document", "progress", "percentage")
	if !ok {
		return
	}
	var desired manualPosition
	var percentage *float64
	if len(fields) != 3 || json.Unmarshal(fields["document"], &desired.Document) != nil || json.Unmarshal(fields["progress"], &desired.Progress) != nil || json.Unmarshal(fields["percentage"], &percentage) != nil || percentage == nil {
		manualFailure(w, 400, "invalid_request", false)
		return
	}
	desired.Percentage = *percentage
	if !manualDocumentRE.MatchString(desired.Document) || !utf8.ValidString(desired.Progress) || len(desired.Progress) > 16*1024 || strings.TrimSpace(desired.Progress) == "" || strings.ContainsFunc(desired.Progress, unicode.IsControl) || math.IsNaN(*percentage) || math.IsInf(*percentage, 0) || *percentage < 0 || *percentage > 1 {
		manualFailure(w, 400, "invalid_request", false)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	m := h.manager
	if err := acquire(ctx, m.kgate); err != nil {
		manualBoundaryFailure(w, err, false)
		return
	}
	defer func() { <-m.kgate }()
	h.mu.Lock()
	m.mu.Lock()
	generation := m.ks.generation
	err := h.manualBoundaryLocked(ctx, id, generation)
	k, writable := m.k.(manualWriter)
	m.cleanManualPlansLocked()
	if err != nil {
		manualBoundaryFailure(w, err, false)
	} else if m.creds.Kosync == nil || !writable || !allowed(m.ks, m.factories.Clock()) {
		manualFailure(w, 409, "credentials_unavailable", false)
	} else if len(m.manualPlans) >= 16 {
		manualFailure(w, 429, "plan_limit", false)
	}
	ready := err == nil && m.creds.Kosync != nil && writable && allowed(m.ks, m.factories.Clock()) && len(m.manualPlans) < 16
	m.mu.Unlock()
	h.mu.Unlock()
	if !ready {
		return
	}
	var before manualSnapshot
	err = h.manualIO(ctx, id, generation, func(ctx context.Context) error {
		var e error
		before, e = manualRead(ctx, k, desired.Document)
		return e
	})
	token, tokenErr := randomToken()
	h.manualPublish(w, ctx, id, generation, false, func() {
		if err != nil {
			manualTargetFailure(w, err)
			return
		}
		if tokenErr != nil {
			manualFailure(w, 503, "unavailable", false)
			return
		}
		plan := manualPlan{sha256.Sum256([]byte(id)), generation, m.factories.Clock().Add(2 * time.Minute), k, desired, before}
		if m.manualPlans == nil {
			m.manualPlans = make(map[[32]byte]manualPlan)
		}
		m.manualPlans[sha256.Sum256([]byte(token))] = plan
		state := "present"
		warnings := []string{manualPositionWarning}
		initialize := before.kind != "present"
		if initialize {
			state = "not_found"
			warnings = append(warnings, manualInitializeWarning)
		}
		send(w, 200, map[string]any{"plan_token": token, "expires_at": plan.expires.UTC(), "source_kind": manualSource, "document": desired.Document, "progress": desired.Progress, "percentage": desired.Percentage, "target_state": state, "before": before.p, "requires_initialize": initialize, "warnings": warnings})
	})
}

func (h *Handler) manualCommit(w http.ResponseWriter, r *http.Request, id string, bearer bool) {
	if bearer || id == "" {
		manualFailure(w, 401, "session_required", false)
		return
	}
	fields, ok := manualObject(w, r, "plan_token", "allow_initialize")
	if !ok {
		return
	}
	var token string
	var allow bool
	if json.Unmarshal(fields["plan_token"], &token) != nil {
		manualFailure(w, 400, "invalid_request", false)
		return
	}
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(decoded) != 32 || base64.RawURLEncoding.EncodeToString(decoded) != token {
		manualFailure(w, 400, "invalid_request", false)
		return
	}
	if raw, present := fields["allow_initialize"]; present {
		var value *bool
		if json.Unmarshal(raw, &value) != nil || value == nil {
			manualFailure(w, 400, "invalid_request", false)
			return
		}
		allow = *value
	}
	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	m := h.manager
	if err := acquire(ctx, m.kgate); err != nil {
		manualBoundaryFailure(w, err, false)
		return
	}
	defer func() { <-m.kgate }()
	h.mu.Lock()
	m.mu.Lock()
	key := sha256.Sum256([]byte(token))
	m.cleanManualPlansLocked()
	plan, found := m.manualPlans[key]
	if !found || plan.owner != sha256.Sum256([]byte(id)) {
		m.mu.Unlock()
		h.mu.Unlock()
		manualFailure(w, 409, "plan_unavailable", false)
		return
	}
	err = h.manualBoundaryLocked(ctx, id, plan.generation)
	if err != nil {
		manualBoundaryFailure(w, err, false)
	} else if m.creds.Kosync == nil || m.k == nil || !allowed(m.ks, m.factories.Clock()) {
		manualFailure(w, 409, "credentials_unavailable", false)
	} else if plan.before.kind != "present" && !allow {
		manualFailure(w, 409, "initialize_confirmation_required", false)
	} else {
		// Consume atomically before ANY provider I/O. All manual work shares the
		// KOSync gate with reads/tests, so double commits cannot both write.
		delete(m.manualPlans, key)
	}
	ready := err == nil && m.creds.Kosync != nil && m.k != nil && allowed(m.ks, m.factories.Clock()) && (plan.before.kind == "present" || allow)
	m.mu.Unlock()
	h.mu.Unlock()
	if !ready {
		return
	}
	var current manualSnapshot
	err = h.manualIO(ctx, id, plan.generation, func(ctx context.Context) error {
		var e error
		current, e = manualRead(ctx, plan.client, plan.desired.Document)
		return e
	})
	if err != nil || !sameManualSnapshot(plan.before, current) || matchesManualPosition(current, plan.desired) {
		h.manualPublish(w, ctx, id, plan.generation, false, func() {
			switch {
			case err != nil:
				manualTargetFailure(w, err)
			case !sameManualSnapshot(plan.before, current):
				manualFailure(w, 409, "target_changed", false)
			default:
				send(w, 200, manualOutcome("already_current", false, false, "none", false))
			}
		})
		return
	}
	// This pre-read is NOT atomic compare-and-swap. Another device can change
	// the target between the check and PUT; serialization only covers this app.
	attempted := false
	var ack *kosync.WriteResult
	putErr := h.manualIO(ctx, id, plan.generation, func(ctx context.Context) error {
		attempted = true
		var e error
		ack, e = plan.client.WriteProgress(ctx, plan.desired.Document, plan.desired.Progress, plan.desired.Percentage)
		return e
	})
	if !attempted {
		h.manualPublish(w, ctx, id, plan.generation, false, func() { manualBoundaryFailure(w, putErr, false) })
		return
	}
	acknowledgement := "none"
	if putErr == nil {
		if ack != nil && ack.Document == plan.desired.Document && (ack.Acknowledgement == "standard" || ack.Acknowledgement == "grimmory_status") {
			acknowledgement = ack.Acknowledgement
		} else {
			putErr = kosync.ErrProtocol
		}
	}
	// Never retry a PUT, including malformed acknowledgements or transport
	// failures. Reconcile at most once using the captured original client.
	var after manualSnapshot
	readErr := h.manualIO(ctx, id, plan.generation, func(ctx context.Context) error {
		var e error
		after, e = manualRead(ctx, plan.client, plan.desired.Document)
		return e
	})
	h.manualPublish(w, ctx, id, plan.generation, true, func() {
		state := "outcome_unknown"
		verified := readErr == nil && matchesManualPosition(after, plan.desired)
		if verified {
			state = "verified"
		}
		send(w, 200, manualOutcome(state, true, verified, acknowledgement, putErr != nil))
	})
}

func manualOutcome(state string, attempted, verified bool, acknowledgement string, uncertain bool) map[string]any {
	warnings := []string{manualPositionWarning}
	if attempted && !verified {
		warnings = append(warnings, manualUnknownWarning)
	} else if uncertain {
		warnings = append(warnings, "The write acknowledgement was uncertain; the requested position was observed by the readback. Do not retry the write.")
	}
	return map[string]any{"state": state, "source_kind": manualSource, "write_attempted": attempted, "readback_verified": verified, "acknowledgement": acknowledgement, "uncertain_write_ack": uncertain, "warnings": warnings}
}

package connect

import (
	"context"
	"errors"
	"sync"
	"time"

	"kindlesyncer/internal/amazon"
	"kindlesyncer/internal/config"
	"kindlesyncer/internal/kosync"
	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
)

type AmazonReader interface {
	ReadProgress(context.Context, string) (*amazon.Progress, error)
}
type KosyncReader interface {
	ReadProgress(context.Context, string) (*kosync.Progress, error)
}
type NativeReader interface {
	ReadProgress(context.Context, string) (*nativekindle.Progress, error)
}
type LibraryReader interface {
	ReadLibrary(context.Context) (*nativekindle.LibraryResult, error)
}
type RawLibraryCapture interface {
	Active() bool
	WithConsent(context.Context) context.Context
}

type Factories struct {
	Library      func(*registration.Credentials) (LibraryReader, error)
	Native       func(*registration.Credentials) (NativeReader, error)
	Amazon       func(config.Credentials) (AmazonReader, error)
	Kosync       func(config.Credentials) (KosyncReader, error)
	Clock        func() time.Time
	LibraryDebug nativekindle.LibraryDebugOptions
	LibraryRaw   RawLibraryCapture
	// Shared provider gate bounds actual network reads across tenants.
	Gate chan struct{}
}
type ConnectionStatus struct {
	State   string `json:"state"`
	Message string `json:"message"`
	Mode    string `json:"mode,omitempty"`
}
type RegistrationStatus struct {
	Available    bool                     `json:"available"`
	Experimental bool                     `json:"experimental"`
	State        string                   `json:"state"`
	Message      string                   `json:"message"`
	Marketplace  registration.Marketplace `json:"marketplace,omitempty"`
}
type Status struct {
	Amazon       ConnectionStatus   `json:"amazon"`
	Kosync       ConnectionStatus   `json:"kosync"`
	Registration RegistrationStatus `json:"registration"`
}
type providerState struct {
	status     ConnectionStatus
	generation uint64
	until      time.Time
	delay      time.Duration
}
type Manager struct {
	mu               sync.Mutex
	vault            *Vault
	creds            credentials
	factories        Factories
	a                AmazonReader
	k                KosyncReader
	as, ks           providerState
	agate, kgate     chan struct{}
	nativeBusy       bool
	nativeGeneration uint64
	nativeUntil      time.Time
	libraryUntil     time.Time
	manualPlans      map[[32]byte]manualPlan // bounded, expiring, session/generation-bound RAM only
}

var ErrUnavailable = errors.New("connection is not available")

func NewManager(v *Vault, env config.Credentials, f Factories) (*Manager, error) {
	if v == nil {
		return nil, ErrVault
	}
	if f.Clock == nil {
		f.Clock = time.Now
	}
	if f.Library == nil {
		f.Library = func(c *registration.Credentials) (LibraryReader, error) {
			return nativekindle.NewLibrary(c, nil, f.Clock, f.LibraryDebug)
		}
	}
	if f.Native == nil {
		f.Native = func(c *registration.Credentials) (NativeReader, error) { return nativekindle.New(c, nil, f.Clock) }
	}
	if f.Amazon == nil {
		f.Amazon = func(c config.Credentials) (AmazonReader, error) {
			return amazon.New(c.AmazonCookie, c.AmazonToken, nil)
		}
	}
	if f.Kosync == nil {
		f.Kosync = func(c config.Credentials) (KosyncReader, error) {
			return kosync.New(c.KosyncURL, c.KosyncUser, c.KosyncKey, "kindlesyncer", "kindlesyncer", nil)
		}
	}
	c, found, err := v.load()
	if err != nil {
		return nil, err
	}
	if !found {
		if env.AmazonCookie != "" || env.AmazonToken != "" {
			c.Amazon = &amazonCredentials{env.AmazonCookie, env.AmazonToken}
		}
		if env.KosyncURL != "" || env.KosyncUser != "" || env.KosyncKey != "" {
			c.Kosync = &kosyncCredentials{env.KosyncURL, env.KosyncUser, env.KosyncKey}
		}
	}
	m := &Manager{vault: v, creds: c, factories: f, agate: make(chan struct{}, 1), kgate: make(chan struct{}, 1)}
	if c.Amazon != nil {
		m.a, err = f.Amazon(amazonConfig(c.Amazon))
		if err != nil {
			return nil, errors.New("invalid amazon credentials")
		}
	}
	if c.Kosync != nil {
		m.k, err = f.Kosync(kosyncConfig(c.Kosync))
		if err != nil {
			return nil, errors.New("invalid kosync credentials")
		}
	}
	m.reset(&m.as, m.a != nil, "cloud_reader")
	m.reset(&m.ks, m.k != nil, "")
	return m, nil
}
func amazonConfig(c *amazonCredentials) config.Credentials {
	return config.Credentials{AmazonCookie: c.Cookie, AmazonToken: c.Token}
}
func kosyncConfig(c *kosyncCredentials) config.Credentials {
	return config.Credentials{KosyncURL: c.URL, KosyncUser: c.Username, KosyncKey: c.Key}
}
func (m *Manager) reset(s *providerState, configured bool, mode string) {
	s.generation++
	s.until = time.Time{}
	s.delay = 0
	s.status = ConnectionStatus{State: "not_configured", Message: "No local credentials configured.", Mode: mode}
	if configured {
		s.status.State = "configured"
		s.status.Message = "Credentials saved; connection not yet verified."
	}
}
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	reg := RegistrationStatus{Available: true, Experimental: true, State: "not_registered", Message: "Experimental Audible iPhone compatibility profile. Manual experimental PDOC read available; automatic sync, conversion and writes are not implemented. Cloud Reader is separate."}
	if m.creds.Native != nil {
		reg.State = "registered_unverified"
		if marketplace, err := registration.ParseMarketplace(string(m.creds.Native.Marketplace)); err == nil {
			reg.Marketplace = marketplace
		}
		reg.Message = "Device credentials saved. Manual experimental PDOC read available; automatic sync, conversion and writes are not implemented. Cloud Reader is separate and is not connected by registration. Local deletion does not revoke the Amazon device."
	}
	return Status{m.as.status, m.ks.status, reg}
}
func (m *Manager) SaveAmazon(cookie, token string) error {
	// Validate independently of injected factories, without making requests.
	if _, err := amazon.New(cookie, token, nil); err != nil {
		return errors.New("invalid amazon credentials")
	}
	a, err := m.factories.Amazon(config.Credentials{AmazonCookie: cookie, AmazonToken: token})
	if err != nil {
		return errors.New("invalid amazon credentials")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.creds
	c.Amazon = &amazonCredentials{cookie, token}
	if err = m.vault.save(c); err != nil {
		return err
	}
	m.creds = c
	m.a = a
	m.reset(&m.as, true, "cloud_reader")
	return nil
}
func (m *Manager) SaveKosync(url, user, key string) error {
	if _, err := kosync.New(url, user, key, "kindlesyncer", "kindlesyncer", nil); err != nil {
		return errors.New("invalid kosync credentials or HTTPS URL")
	}
	k, err := m.factories.Kosync(config.Credentials{KosyncURL: url, KosyncUser: user, KosyncKey: key})
	if err != nil {
		return errors.New("invalid kosync credentials")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.creds
	c.Kosync = &kosyncCredentials{url, user, key}
	if err = m.vault.save(c); err != nil {
		return err
	}
	m.creds = c
	m.k = k
	m.reset(&m.ks, true, "")
	return nil
}
func (m *Manager) Disconnect(provider string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.creds
	switch provider {
	case "amazon":
		c.Amazon = nil
	case "kosync":
		c.Kosync = nil
	case "registration":
		c.Native = nil
	default:
		return ErrUnavailable
	}
	if err := m.vault.save(c); err != nil {
		return err
	}
	m.creds = c
	switch provider {
	case "amazon":
		m.a = nil
		m.reset(&m.as, false, "cloud_reader")
	case "kosync":
		m.k = nil
		m.reset(&m.ks, false, "")
	case "registration":
		m.nativeGeneration++
	}
	return nil
}
func allowed(s providerState, now time.Time) bool {
	return s.status.State != "not_configured" && s.status.State != "needs_reauth" && s.status.State != "challenge" && !now.Before(s.until)
}
func (m *Manager) record(s *providerState, g uint64, err error, isAmazon bool) {
	if s.generation != g {
		return
	}
	switch {
	case err == nil:
		s.delay = 0
		s.until = time.Time{}
		s.status.State = "connected"
		s.status.Message = "Read-only connection verified."
	case errors.Is(err, amazon.ErrAuthentication) || errors.Is(err, kosync.ErrAuthentication):
		s.status.State = "needs_reauth"
		s.status.Message = "Authentication failed; reconnect to resume reads."
	case isAmazon && errors.Is(err, amazon.ErrChallenge):
		s.status.State = "challenge"
		s.status.Message = "Amazon requires attention; reconnect after resolving it on Amazon."
	case errors.Is(err, amazon.ErrNetwork) || errors.Is(err, amazon.ErrRateLimit) || errors.Is(err, kosync.ErrTransient):
		s.delay *= 2
		if s.delay < time.Minute {
			s.delay = time.Minute
		}
		if s.delay > time.Hour {
			s.delay = time.Hour
		}
		s.until = m.factories.Clock().Add(s.delay)
		s.status.State = "cooldown"
		s.status.Message = "Provider temporarily unavailable; reads will retry after cooldown."
	default:
		s.status.State = "configured"
		s.status.Message = "Read verification failed. Credentials remain configured."
	}
}
func acquire(ctx context.Context, gate chan struct{}) error {
	select {
	case gate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (m *Manager) ReadAmazon(ctx context.Context, asin string) (*amazon.Progress, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := acquire(ctx, m.agate); err != nil {
		return nil, err
	}
	defer func() { <-m.agate }()
	m.mu.Lock()
	a, s := m.a, m.as
	ok := allowed(s, m.factories.Clock())
	m.mu.Unlock()
	if a == nil || !ok {
		return nil, ErrUnavailable
	}
	if m.factories.Gate != nil {
		if err := acquire(ctx, m.factories.Gate); err != nil {
			return nil, err
		}
		defer func() { <-m.factories.Gate }()
	}
	p, err := a.ReadProgress(ctx, asin)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.generation != m.as.generation {
		return nil, ErrUnavailable
	}
	m.record(&m.as, s.generation, err, true)
	return p, err
}
func (m *Manager) readKosync(ctx context.Context, document string, test bool) (*kosync.Progress, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := acquire(ctx, m.kgate); err != nil {
		return nil, err
	}
	defer func() { <-m.kgate }()
	m.mu.Lock()
	k, s := m.k, m.ks
	ok := allowed(s, m.factories.Clock())
	m.mu.Unlock()
	if k == nil || !ok {
		return nil, ErrUnavailable
	}
	if m.factories.Gate != nil {
		if err := acquire(ctx, m.factories.Gate); err != nil {
			return nil, err
		}
		defer func() { <-m.factories.Gate }()
	}
	var p *kosync.Progress
	var err error
	if test {
		if auth, ok := k.(interface {
			Auth(context.Context) (bool, error)
		}); ok {
			var success bool
			success, err = auth.Auth(ctx)
			if !success && err == nil {
				err = kosync.ErrProtocol
			}
		} else {
			err = kosync.ErrProtocol
		}
	} else {
		p, err = k.ReadProgress(ctx, document)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.generation != m.ks.generation {
		return nil, ErrUnavailable
	}
	m.record(&m.ks, s.generation, err, false)
	return p, err
}
func (m *Manager) TestKosync(ctx context.Context) error {
	_, err := m.readKosync(ctx, "", true)
	return err
}

// Poll uses only provider read APIs; one provider's failure never pauses the other.
func (m *Manager) Poll(ctx context.Context, b config.BookMapping) map[string]any {
	result := make(map[string]any)
	if p, err := m.ReadAmazon(ctx, b.ASIN); err == nil {
		if p == nil {
			result["kindle"] = nil
		} else {
			result["kindle"] = p
		}
	}
	if p, err := m.readKosync(ctx, b.KosyncDocument, false); err == nil {
		if p == nil {
			result["kosync"] = nil
		} else {
			result["kosync"] = p
		}
	}
	if ctx.Err() != nil {
		return map[string]any{}
	}
	return result
}

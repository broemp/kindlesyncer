package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"syscall"
	"time"

	"kindlesyncer/internal/config"
	"kindlesyncer/internal/connect"
	"kindlesyncer/internal/observer"
	"kindlesyncer/internal/registration"
	"kindlesyncer/internal/webui"
)

type tenantEntry struct {
	ID     string `json:"id"`
	Legacy bool   `json:"legacy,omitempty"`
}
type tenantRegistry struct {
	Version       int           `json:"version"`
	IssuerBinding string        `json:"issuer_binding"`
	Users         []tenantEntry `json:"users"`
}
type tenantRuntime struct {
	observer *observer.Observer
	handler  *connect.Handler
}
type tenantStore struct {
	mu       sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	cfg      config.Config
	creds    config.Credentials
	deps     Dependencies
	key      []byte
	root     string
	registry tenantRegistry
	runtimes map[string]*tenantRuntime
	gate     chan struct{}
	closed   bool
}

var opaqueID = regexp.MustCompile(`^[0-9a-f]{64}$`)
var errTenant = errors.New("tenant storage unavailable")

func newTenantStore(ctx context.Context, cfg config.Config, creds config.Credentials, deps Dependencies) (*tenantStore, error) {
	if creds.Auth.MaxUsers < 1 || creds.Auth.MaxUsers > 128 || creds.Auth.ProviderParallelism < 1 || creds.Auth.ProviderParallelism > 32 {
		return nil, errTenant
	}
	key, e := connect.ReadMasterKey(creds.MasterKeyFile)
	if e != nil {
		return nil, errTenant
	}
	runtimeCtx, cancel := context.WithCancel(ctx)
	s := &tenantStore{ctx: runtimeCtx, cancel: cancel, cfg: cfg, creds: creds, deps: deps, key: key, root: cfg.Database + ".users", registry: tenantRegistry{Version: 1, IssuerBinding: connect.PrincipalID(key, creds.Auth.Issuer, ""), Users: []tenantEntry{}}, runtimes: map[string]*tenantRuntime{}, gate: make(chan struct{}, creds.Auth.ProviderParallelism)}
	fail := func() (*tenantStore, error) { s.Close(); return nil, errTenant }
	if connect.PrivateDirectory(s.root) != nil {
		return fail()
	}
	b, e := connect.ReadPrivateFile(filepath.Join(s.root, "registry.json"), 65536)
	if e == nil {
		if json.Unmarshal(b, &s.registry) != nil || s.registry.Version != 1 || s.registry.Users == nil || s.registry.IssuerBinding != connect.PrincipalID(key, creds.Auth.Issuer, "") {
			return fail()
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return fail()
	}
	if len(s.registry.Users) > creds.Auth.MaxUsers {
		return fail()
	}
	seen := map[string]bool{}
	for _, entry := range s.registry.Users {
		if !opaqueID.MatchString(entry.ID) || seen[entry.ID] {
			return fail()
		}
		seen[entry.ID] = true
		if entry.Legacy && (creds.Auth.LegacyOwnerSubject == "" || entry.ID != connect.PrincipalID(key, creds.Auth.Issuer, creds.Auth.LegacyOwnerSubject)) {
			return fail()
		}
	}
	// Explicit owner configuration may follow the owner's first isolated login.
	// Preserve that isolated directory; do not reuse its mappings for legacy state.
	promoted := false
	for i := range s.registry.Users {
		entry := &s.registry.Users[i]
		if !entry.Legacy && creds.Auth.LegacyOwnerSubject != "" && entry.ID == connect.PrincipalID(key, creds.Auth.Issuer, creds.Auth.LegacyOwnerSubject) {
			entry.Legacy = true
			promoted = true
		}
	}
	if promoted {
		if _, e := connect.AtomicPrivateJSON(filepath.Join(s.root, "registry.json"), s.registry); e != nil {
			return fail()
		}
	}
	for _, entry := range s.registry.Users {
		runtime, e := s.open(entry)
		if e != nil {
			return fail()
		}
		s.runtimes[entry.ID] = runtime
	}
	return s, nil
}
func (s *tenantStore) Resolve(p connect.Principal) (*connect.Handler, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil || p.Issuer != s.creds.Auth.Issuer || p.Subject == "" {
		return nil, errTenant
	}
	id := connect.PrincipalID(s.key, p.Issuer, p.Subject)
	if r := s.runtimes[id]; r != nil {
		return r.handler, nil
	}
	if len(s.registry.Users) >= s.creds.Auth.MaxUsers {
		return nil, errTenant
	}
	entry := tenantEntry{ID: id, Legacy: s.creds.Auth.LegacyOwnerSubject != "" && p.Subject == s.creds.Auth.LegacyOwnerSubject}
	r, e := s.open(entry)
	if e != nil {
		return nil, errTenant
	}
	updated := tenantRegistry{Version: 1, IssuerBinding: s.registry.IssuerBinding, Users: append(append([]tenantEntry{}, s.registry.Users...), entry)}
	committed, e := connect.AtomicPrivateJSON(filepath.Join(s.root, "registry.json"), updated)
	if !committed {
		r.observer.Close()
		return nil, errTenant
	}
	s.registry = updated
	s.runtimes[id] = r
	// A post-rename directory-sync error cannot discard a provisioned runtime.
	if e != nil {
		return nil, errTenant
	}
	return r.handler, nil
}
func (s *tenantStore) open(entry tenantEntry) (*tenantRuntime, error) {
	cfg := s.cfg
	dir := filepath.Join(s.root, entry.ID)
	if e := connect.PrivateDirectory(dir); e != nil {
		return nil, e
	}
	mappingFile := filepath.Join(dir, "mappings.json")
	if entry.Legacy {
		mappingFile = filepath.Join(dir, "legacy-mappings.json")
	}
	cfg.Books = []config.BookMapping{}
	b, e := connect.ReadPrivateFile(mappingFile, 256000)
	if e == nil {
		var m struct {
			Books []config.BookMapping `json:"books"`
		}
		if json.Unmarshal(b, &m) != nil || config.ValidateMappings(m.Books) != nil {
			return nil, errTenant
		}
		cfg.Books = m.Books
	} else if !errors.Is(e, os.ErrNotExist) {
		return nil, errTenant
	} else if entry.Legacy {
		cfg.Books = append([]config.BookMapping{}, s.cfg.Books...)
	}
	var vault *connect.Vault
	if entry.Legacy {
		cfg.Database = s.cfg.Database
		vault, e = connect.NewVault(cfg.Database+".credentials", s.creds.MasterKeyFile)
	} else {
		cfg.Database = filepath.Join(dir, "observer.sqlite3")
		if info, err := os.Lstat(cfg.Database); err == nil {
			if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
				return nil, errTenant
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, errTenant
		}
		vault, e = connect.NewTenantVault(filepath.Join(dir, "credentials"), s.key, entry.ID)
	}
	if e != nil {
		return nil, e
	}
	// Even an explicitly assigned legacy owner loads only existing vault state;
	// OIDC never reads global provider environment credentials.
	manager, e := connect.NewManager(vault, config.Credentials{}, connect.Factories{Amazon: s.deps.AmazonFactory, Kosync: s.deps.KosyncFactory, Clock: s.deps.Clock, Gate: s.gate, LibraryDebug: s.deps.LibraryDebug, LibraryRaw: s.deps.LibraryRaw})
	if e != nil {
		return nil, e
	}
	o, e := observer.New(cfg, manager.Poll)
	if e != nil {
		return nil, e
	}
	set := func(books []config.BookMapping) error {
		return o.ReplaceMappings(s.ctx, books, func(b []config.BookMapping) (bool, error) {
			return connect.AtomicPrivateJSON(mappingFile, map[string]any{"books": b})
		})
	}
	reg := s.deps.Registration
	if reg == nil {
		reg = registration.New(nil)
	}
	server, e := observer.NewServer(o, "", observer.ServerOptions{Connections: manager, Registration: gatedRegistration{reg, s.gate}, Clock: s.deps.Clock, PublicOrigin: s.creds.PublicOrigin, OIDC: true, SetMappings: set})
	if e != nil {
		o.Close()
		return nil, e
	}
	if e = o.Start(s.ctx); e != nil {
		o.Close()
		return nil, e
	}
	return &tenantRuntime{o, server.Handler.(*connect.Handler)}, nil
}
func (s *tenantStore) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	s.cancel()
	for _, r := range s.runtimes {
		r.observer.Stop()
	}
	for _, r := range s.runtimes {
		r.observer.Close()
	}
	clear(s.key)
}

type gatedRegistration struct {
	connect.RegistrationClient
	gate chan struct{}
}

func (g gatedRegistration) Complete(ctx context.Context, tx *registration.Transaction, landing string) (*registration.Credentials, error) {
	select {
	case g.gate <- struct{}{}:
		defer func() { <-g.gate }()
		return g.RegistrationClient.Complete(ctx, tx, landing)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func runOIDC(ctx context.Context, cfg config.Config, creds config.Credentials, once bool, deps Dependencies) error {
	if once {
		return errors.New("once mode is not supported in OIDC mode")
	}
	if e := cfg.ValidateHTTPBind(creds.PublicOrigin); e != nil {
		return e
	}
	syscall.Umask(0077)
	s, e := newTenantStore(ctx, cfg, creds, deps)
	if e != nil {
		return e
	}
	defer s.Close()
	handler, e := connect.NewOIDCHandler(ctx, connect.OIDCOptions{Auth: creds.Auth, PublicOrigin: creds.PublicOrigin, Static: webui.Handler(), Resolve: s.Resolve, HTTPClient: deps.OIDCHTTPClient, Clock: deps.Clock, ProviderGate: s.gate})
	if e != nil {
		return e
	}
	// Use the same HTTP bounds as legacy composition without opening legacy DB.
	server := &http.Server{Addr: net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)), Handler: handler, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 * 1024, BaseContext: func(net.Listener) context.Context { return ctx }}
	listen := deps.Listen
	if listen == nil {
		listen = net.Listen
	}
	listener, e := listen("tcp", server.Addr)
	if e != nil {
		return e
	}
	defer listener.Close()
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case e = <-done:
		if errors.Is(e, http.ErrServerClosed) {
			return nil
		}
		return e
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if e = server.Shutdown(shutdown); e != nil {
			server.Close()
			return e
		}
		e = <-done
		if errors.Is(e, http.ErrServerClosed) {
			return nil
		}
		return e
	}
}

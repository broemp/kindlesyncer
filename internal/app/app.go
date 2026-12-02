// Package app composes the read-only observer and provider clients.
package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"kindlesyncer/internal/amazon"
	"kindlesyncer/internal/config"
	"kindlesyncer/internal/connect"
	"kindlesyncer/internal/kosync"
	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/observer"
	"kindlesyncer/internal/webui"
)

type AmazonReader = connect.AmazonReader
type KosyncReader = connect.KosyncReader

type providerState struct {
	paused bool
	until  time.Time
	delay  time.Duration
}

// PollingCallback returns a read-only callback with provider-wide cooldowns.
// The callback serializes calls so cooldown state is shared safely across books.
func PollingCallback(a AmazonReader, k KosyncReader, clock func() time.Time) observer.PollFunc {
	if clock == nil {
		clock = time.Now
	}
	var mu sync.Mutex
	var as, ks providerState
	return func(ctx context.Context, book config.BookMapping) map[string]any {
		mu.Lock()
		defer mu.Unlock()
		result := make(map[string]any)
		read := func(name string, state *providerState, fetch func() (any, error), pause, transient func(error) bool) {
			if ctx.Err() != nil || state.paused || (state.delay > 0 && clock().Before(state.until)) {
				return
			}
			value, err := fetch()
			if ctx.Err() != nil {
				return
			}
			switch {
			case err == nil:
				state.delay = 0
				result[name] = value
			case pause(err):
				state.paused = true
			case transient(err):
				state.delay *= 2
				if state.delay < time.Minute {
					state.delay = time.Minute
				}
				if state.delay > time.Hour {
					state.delay = time.Hour
				}
				state.until = clock().Add(state.delay)
			}
		}
		read("kindle", &as, func() (any, error) {
			p, e := a.ReadProgress(ctx, book.ASIN)
			if p == nil {
				return nil, e
			}
			return p, e
		}, func(e error) bool { return errors.Is(e, amazon.ErrAuthentication) || errors.Is(e, amazon.ErrChallenge) }, func(e error) bool { return errors.Is(e, amazon.ErrNetwork) || errors.Is(e, amazon.ErrRateLimit) })
		read("kosync", &ks, func() (any, error) {
			p, e := k.ReadProgress(ctx, book.KosyncDocument)
			if p == nil {
				return nil, e
			}
			return p, e
		}, func(e error) bool { return errors.Is(e, kosync.ErrAuthentication) }, func(e error) bool { return errors.Is(e, kosync.ErrTransient) })
		if ctx.Err() != nil {
			return map[string]any{}
		}
		return result
	}
}

type LibraryRawLifecycle interface {
	connect.RawLibraryCapture
	Close()
}

// Dependencies permits offline composition; nil fields select production defaults.
type Dependencies struct {
	LookupEnv      func(string) (string, bool)
	LoadConfig     func(string) (config.Config, error)
	AmazonFactory  func(config.Credentials) (AmazonReader, error)
	KosyncFactory  func(config.Credentials) (KosyncReader, error)
	Clock          func() time.Time
	LibraryDebug   nativekindle.LibraryDebugOptions // process opt-in, catalog only
	LibraryRaw     LibraryRawLifecycle
	Registration   connect.RegistrationClient
	OIDCHTTPClient *http.Client // controlled TLS IdP fixtures; nil uses system roots
	// Listen overrides listener creation for offline testing. NewServer still
	// validates the configured address before this hook is called.
	Listen func(network, address string) (net.Listener, error)
}

// Run creates private state, performs one poll or serves until cancellation.
func Run(ctx context.Context, cfg config.Config, creds config.Credentials, once bool, deps Dependencies) error {
	if deps.LibraryRaw != nil {
		defer deps.LibraryRaw.Close()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if creds.Auth.Mode == "oidc" {
		return runOIDC(ctx, cfg, creds, once, deps)
	}
	// As in the Python application, protect newly created SQLite sidecars as well.
	syscall.Umask(0077)
	if err := os.MkdirAll(filepath.Dir(cfg.Database), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(cfg.Database, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		if err = f.Close(); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}
	af := deps.AmazonFactory
	if af == nil {
		af = func(c config.Credentials) (AmazonReader, error) {
			return amazon.New(c.AmazonCookie, c.AmazonToken, nil)
		}
	}
	kf := deps.KosyncFactory
	if kf == nil {
		kf = func(c config.Credentials) (KosyncReader, error) {
			return kosync.New(c.KosyncURL, c.KosyncUser, c.KosyncKey, "kindlesyncer", "kindlesyncer", nil)
		}
	}
	vault, err := connect.NewVault(cfg.Database+".credentials", creds.MasterKeyFile)
	if err != nil {
		return err
	}
	manager, err := connect.NewManager(vault, creds, connect.Factories{Amazon: af, Kosync: kf, Clock: deps.Clock, LibraryDebug: deps.LibraryDebug, LibraryRaw: deps.LibraryRaw})
	if err != nil {
		return err
	}
	o, err := observer.New(cfg, manager.Poll)
	if err != nil {
		return err
	}
	defer o.Close()
	if once {
		ok, err := o.PollOnce(ctx)
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if !ok {
			return errors.New("poll already running")
		}
		return nil
	}
	server, err := observer.NewServer(o, creds.APIToken, observer.ServerOptions{Static: webui.Handler(), Connections: manager, Registration: deps.Registration, Clock: deps.Clock, PublicOrigin: creds.PublicOrigin})
	if err != nil {
		return err
	}
	// Setup/test HTTP reads share application cancellation just like the poller.
	server.BaseContext = func(net.Listener) context.Context { return ctx }
	listen := deps.Listen
	if listen == nil {
		listen = net.Listen
	}
	listener, err := listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err = o.Start(ctx); err != nil {
		return err
	}
	defer o.Stop()
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err = <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = server.Shutdown(shutdownCtx)
		if err != nil {
			_ = server.Close()
			return err
		}
		serveErr := <-done
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return serveErr
		}
		return nil
	}
}

package observer

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"kindlesyncer/internal/config"
	"kindlesyncer/internal/connect"
)

// ServerOptions keeps static assets and connection setup separate from the
// observer's read-only data model. No UI package dependency is required here.
type ServerOptions struct {
	Static       http.Handler
	Connections  *connect.Manager
	Registration connect.RegistrationClient
	Clock        func() time.Time
	PublicOrigin string
	OIDC         bool
	SetMappings  func([]config.BookMapping) error
}

func NewServer(o *Observer, token string, options ...ServerOptions) (*http.Server, error) {
	if o == nil {
		return nil, errors.New("nil observer")
	}
	var opts ServerOptions
	if len(options) > 1 {
		return nil, errors.New("invalid server options")
	}
	if len(options) == 1 {
		opts = options[0]
	}
	if err := o.cfg.ValidateHTTPBind(opts.PublicOrigin); err != nil {
		return nil, err
	}
	data := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		send := func(code int, v any) { w.WriteHeader(code); _ = json.NewEncoder(w).Encode(v) }
		if r.URL.Path == "/api/status" {
			send(200, o.Status())
			return
		}
		books, err := o.Books(r.Context())
		if err != nil {
			send(503, map[string]string{"error": "storage unavailable"})
			return
		}
		send(200, map[string]any{"books": books})
	})
	handler, err := connect.NewHandler(token, opts.Connections, connect.HTTPOptions{Static: opts.Static, Data: data, Clock: opts.Clock, Registration: opts.Registration, PublicOrigin: opts.PublicOrigin, OIDC: opts.OIDC, Mappings: o.Mappings, SetMappings: opts.SetMappings})
	if err != nil {
		return nil, err
	}
	return &http.Server{Addr: net.JoinHostPort(o.cfg.Host, strconv.Itoa(o.cfg.Port)), Handler: handler, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 * 1024}, nil
}

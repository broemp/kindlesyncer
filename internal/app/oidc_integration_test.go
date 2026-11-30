package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kindlesyncer/internal/amazon"
	"kindlesyncer/internal/config"
	"kindlesyncer/internal/connect"
	"kindlesyncer/internal/registration"
	"kindlesyncer/internal/testoidc"
)

type tenantAmazon struct {
	mu    sync.Mutex
	calls int
	owner string
	err   error
}

func (a *tenantAmazon) ReadProgress(_ context.Context, asin string) (*amazon.Progress, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	return &amazon.Progress{ASIN: asin}, a.err
}
func (a *tenantAmazon) count() int { a.mu.Lock(); defer a.mu.Unlock(); return a.calls }

type offlineRegistration struct{}

func (offlineRegistration) BeginForMarketplace(s string) (*registration.Transaction, string, error) {
	return registration.New(nil).BeginForMarketplace(s)
}
func (offlineRegistration) Complete(_ context.Context, tx *registration.Transaction, _ string) (*registration.Credentials, error) {
	return &registration.Credentials{ADPToken: "offline-native-adp", DevicePrivateKey: "offline-native-private", DeviceSerial: "offline-native-serial", Marketplace: tx.Marketplace()}, nil
}

type multiFixture struct {
	t         *testing.T
	cfg       config.Config
	creds     config.Credentials
	deps      Dependencies
	store     *tenantStore
	idp       *testoidc.Provider
	server    *httptest.Server
	client    *http.Client
	h         *connect.OIDCHandler
	providers map[string]*tenantAmazon
	mu        sync.Mutex
}

func newMultiFixture(t *testing.T) *multiFixture {
	t.Helper()
	root := t.TempDir()
	key := filepath.Join(root, "master")
	secret := filepath.Join(root, "client-secret")
	if e := os.WriteFile(key, bytes.Repeat([]byte{7}, 32), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(secret, []byte("fixture-secret"), 0600); e != nil {
		t.Fatal(e)
	}
	f := &multiFixture{t: t, idp: testoidc.New(t), providers: map[string]*tenantAmazon{}}
	f.server = httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(f.server.Close)
	f.client = f.server.Client()
	f.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	f.cfg = config.Config{Database: filepath.Join(root, "legacy.sqlite3"), Host: "127.0.0.1", Port: 8765, IntervalSeconds: 30, Books: []config.BookMapping{{ID: "global-do-not-import", ASIN: "B000000000", KosyncDocument: "global"}}}
	f.creds = config.Credentials{MasterKeyFile: key, PublicOrigin: f.server.URL, APIToken: "global-token-disabled", AmazonCookie: "global-no-import", AmazonToken: "global-no-import", Auth: config.Auth{Mode: "oidc", Issuer: f.idp.Server.URL, ClientID: "fixture-client", ClientSecretFile: secret, MaxUsers: 2, ProviderParallelism: 1}}
	f.deps = Dependencies{Registration: offlineRegistration{}, AmazonFactory: func(c config.Credentials) (AmazonReader, error) {
		a := &tenantAmazon{owner: c.AmazonCookie}
		if c.AmazonCookie == "alice-cookie" {
			a.err = amazon.ErrRateLimit
		}
		f.mu.Lock()
		f.providers[c.AmazonCookie] = a
		f.mu.Unlock()
		return a, nil
	}}
	f.start()
	t.Cleanup(func() { f.store.Close() })
	return f
}
func (f *multiFixture) start() {
	var e error
	f.store, e = newTenantStore(context.Background(), f.cfg, f.creds, f.deps)
	if e != nil {
		f.t.Fatal(e)
	}
	f.h, e = connect.NewOIDCHandler(context.Background(), connect.OIDCOptions{Auth: f.creds.Auth, PublicOrigin: f.creds.PublicOrigin, Resolve: f.store.Resolve, HTTPClient: f.idp.Server.Client(), ProviderGate: f.store.gate})
	if e != nil {
		f.t.Fatal(e)
	}
	f.server.Config.Handler = f.h
}
func (f *multiFixture) request(method, path, body string, cookies []*http.Cookie, csrf string, headers map[string]string) (int, http.Header, []byte) {
	f.t.Helper()
	req, e := http.NewRequest(method, f.server.URL+path, strings.NewReader(body))
	if e != nil {
		f.t.Fatal(e)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, e := f.client.Do(req)
	if e != nil {
		f.t.Fatal(e)
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(resp.Body)
	if e != nil {
		f.t.Fatal(e)
	}
	return resp.StatusCode, resp.Header, b
}
func (f *multiFixture) login(subject string) (*http.Cookie, string) {
	f.t.Helper()
	f.idp.Mutate(func(c map[string]any) { c["sub"] = subject })
	status, headers, b := f.request("GET", "/auth/oidc/login", "", nil, "", nil)
	if status != 302 {
		f.t.Fatal(status, string(b))
	}
	flow := (&http.Response{Header: headers}).Cookies()[0]
	client := *f.idp.Server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, e := client.Get(headers.Get("Location"))
	if e != nil {
		f.t.Fatal(e)
	}
	resp.Body.Close()
	callback, e := url.Parse(resp.Header.Get("Location"))
	if e != nil {
		f.t.Fatal(e)
	}
	if callback.Scheme+"://"+callback.Host != f.server.URL {
		f.t.Fatal("wrong fixed callback")
	}
	status, headers, b = f.request("GET", callback.RequestURI(), "", []*http.Cookie{flow}, "", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if status != 303 {
		f.t.Fatal("callback", status, string(b))
	}
	var session *http.Cookie
	for _, c := range (&http.Response{Header: headers}).Cookies() {
		if c.Name == "kindlesyncer_session" {
			session = c
		}
	}
	if session == nil {
		f.t.Fatal("no app session")
	}
	status, _, b = f.request("GET", "/api/session", "", []*http.Cookie{session}, "", nil)
	var out struct {
		CSRF     string            `json:"csrf_token"`
		Identity connect.Principal `json:"identity"`
	}
	if status != 200 || json.Unmarshal(b, &out) != nil || out.Identity.Subject != subject || out.CSRF == "" {
		f.t.Fatal("own identity", status, string(b))
	}
	return session, out.CSRF
}
func (f *multiFixture) expect(status int, method, path, body string, cookie *http.Cookie, csrf string) []byte {
	f.t.Helper()
	var cookies []*http.Cookie
	if cookie != nil {
		cookies = append(cookies, cookie)
	}
	got, _, b := f.request(method, path, body, cookies, csrf, map[string]string{"Origin": f.server.URL})
	if got != status {
		f.t.Fatalf("%s %s: %d want %d %s", method, path, got, status, b)
	}
	return b
}
func TestOIDCTwoPrincipalTLSBackendPersistenceAndBoundaries(t *testing.T) {
	f := newMultiFixture(t)
	// An unassigned legacy database/vault is not opened, even if unusable.
	legacyDB := []byte("opaque-unassigned-database")
	legacyVault := []byte("opaque-unassigned-native-vault")
	os.WriteFile(f.cfg.Database, legacyDB, 0600)
	os.WriteFile(f.cfg.Database+".credentials", legacyVault, 0600)
	alice, ac := f.login("alice")
	bob, bc := f.login("bob")
	for _, c := range []*http.Cookie{alice, bob} {
		b := f.expect(200, "GET", "/api/mappings", "", c, "")
		if string(bytes.TrimSpace(b)) != `{"books":[]}` {
			t.Fatal("global mappings imported", string(b))
		}
		b = f.expect(200, "GET", "/api/connections", "", c, "")
		if strings.Contains(string(b), "registered_unverified") || strings.Contains(string(b), `"state":"configured"`) {
			t.Fatal("global creds imported", string(b))
		}
	}
	f.expect(200, "PUT", "/api/mappings", `{"books":[{"id":"alice-book","asin":"B000000001","kosync_document":"alice_doc"}]}`, alice, ac)
	f.expect(200, "PUT", "/api/mappings", `{"books":[{"id":"bob-book","asin":"B000000002","kosync_document":"bob_doc"}]}`, bob, bc)
	f.expect(200, "PUT", "/api/connections/amazon", `{"cookie":"alice-cookie","device_session_token":"alice-token"}`, alice, ac)
	f.expect(200, "PUT", "/api/connections/amazon", `{"cookie":"bob-cookie","device_session_token":"bob-token"}`, bob, bc)
	f.expect(403, "PUT", "/api/mappings", `{"books":[]}`, alice, bc)
	f.expect(400, "PUT", "/api/mappings", `{"books":[],"tenant":"bob"}`, alice, ac)
	f.expect(400, "PUT", "/api/mappings", `{"books":[{"id":"bad","asin":"invalid","kosync_document":"ok"}]}`, alice, ac)
	f.expect(404, "GET", "/api/books?tenant=bob", "", alice, "")
	status, _, b := f.request("GET", "/api/books", "", []*http.Cookie{alice}, "", map[string]string{"Remote-User": "bob", "X-Forwarded-User": "bob", "X-Auth-Request-User": "bob"})
	if status != 200 || !strings.Contains(string(b), "alice-book") || strings.Contains(string(b), "bob-book") {
		t.Fatal("forged headers", status, string(b))
	}
	status, _, _ = f.request("GET", "/api/books", "", []*http.Cookie{alice}, "", map[string]string{"Authorization": "Bearer global-token-disabled"})
	if status != 401 {
		t.Fatal("global bearer")
	}
	f.expect(401, "POST", "/api/login", `{"token":"global-token-disabled"}`, nil, "")
	// Registration transactions remain tenant/session bound; swapping IDs cannot
	// consume Alice's transaction or write Bob's vault.
	b = f.expect(200, "POST", "/api/amazon/registration/start", `{"confirm_device_registration":true,"marketplace":"de"}`, alice, ac)
	var tx struct {
		ID string `json:"transaction_id"`
	}
	json.Unmarshal(b, &tx)
	complete := `{"transaction_id":"` + tx.ID + `","landing_url":"offline-fixture"}`
	f.expect(400, "POST", "/api/amazon/registration/complete", complete, bob, bc)
	f.expect(200, "POST", "/api/amazon/registration/complete", complete, alice, ac)
	f.expect(400, "POST", "/api/amazon/registration/complete", complete, alice, ac)
	if b = f.expect(200, "GET", "/api/connections", "", bob, ""); strings.Contains(string(b), "registered_unverified") {
		t.Fatal("native credential crossover")
	}
	// Each observer keeps its own jobs, database and provider cooldown.
	key, _ := connect.ReadMasterKey(f.creds.MasterKeyFile)
	defer clear(key)
	aid := connect.PrincipalID(key, f.creds.Auth.Issuer, "alice")
	bid := connect.PrincipalID(key, f.creds.Auth.Issuer, "bob")
	ar := f.store.runtimes[aid]
	br := f.store.runtimes[bid]
	for _, r := range []*tenantRuntime{ar, br} {
		if ran, e := r.observer.PollOnce(context.Background()); e != nil || !ran {
			t.Fatal("poll", ran, e)
		}
	}
	if b = f.expect(200, "GET", "/api/connections", "", alice, ""); !strings.Contains(string(b), `"state":"cooldown"`) {
		t.Fatal(string(b))
	}
	if b = f.expect(200, "GET", "/api/connections", "", bob, ""); !strings.Contains(string(b), `"state":"connected"`) {
		t.Fatal(string(b))
	}
	ar.observer.PollOnce(context.Background())
	br.observer.PollOnce(context.Background())
	if f.providers["alice-cookie"].count() != 1 || f.providers["bob-cookie"].count() != 2 {
		t.Fatal("backoff not per tenant")
	}
	if _, e := f.store.Resolve(connect.Principal{Issuer: f.creds.Auth.Issuer, Subject: "third"}); e == nil {
		t.Fatal("user cap")
	}
	f.expect(200, "DELETE", "/api/session", "", alice, ac)
	if !ar.observer.Status().PollerAlive || !br.observer.Status().PollerAlive {
		t.Fatal("logout or capacity stopped pollers")
	}
	// Mapping persistence failure must not stop existing jobs or replace memory.
	mapping := filepath.Join(f.store.root, bid, "mappings.json")
	if e := os.Rename(mapping, mapping+".saved"); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(mapping, 0700); e != nil {
		t.Fatal(e)
	}
	beforeFailedWrite := f.expect(200, "GET", "/api/books", "", bob, "")
	f.expect(503, "PUT", "/api/mappings", `{"books":[]}`, bob, bc)
	afterFailedWrite := f.expect(200, "GET", "/api/books", "", bob, "")
	if !bytes.Equal(beforeFailedWrite, afterFailedWrite) {
		t.Fatal("failed mapping write changed observations")
	}
	if !br.observer.Status().PollerAlive || len(br.observer.Mappings()) != 1 {
		t.Fatal("mapping failure affected runtime")
	}
	os.Remove(mapping)
	os.Rename(mapping+".saved", mapping)
	for path, want := range map[string][]byte{f.cfg.Database: legacyDB, f.cfg.Database + ".credentials": legacyVault} {
		got, _ := os.ReadFile(path)
		if !bytes.Equal(got, want) {
			t.Fatal("unassigned legacy mutated")
		}
	}
	registry, _ := os.ReadFile(filepath.Join(f.store.root, "registry.json"))
	if bytes.Contains(registry, []byte("alice")) || bytes.Contains(registry, []byte("bob")) {
		t.Fatal("raw principals persisted")
	}
	f.store.Close()
	if ar.observer.Status().PollerAlive || br.observer.Status().PollerAlive {
		t.Fatal("shutdown left pollers alive")
	}
	// Reload the registry before any browser logs in: jobs and mappings survive.
	f.start()
	f.expect(401, "GET", "/api/session", "", bob, "")
	if len(f.store.runtimes) != 2 {
		t.Fatal("restart registry")
	}
	for _, r := range f.store.runtimes {
		if !r.observer.Status().PollerAlive || len(r.observer.Mappings()) != 1 {
			t.Fatal("restart jobs")
		}
	}
	alice, _ = f.login("alice")
	bob, _ = f.login("bob")
	if b = f.expect(200, "GET", "/api/connections", "", alice, ""); !strings.Contains(string(b), "registered_unverified") {
		t.Fatal("native restart", string(b))
	}
	if b = f.expect(200, "GET", "/api/books", "", bob, ""); !strings.Contains(string(b), "bob-book") || strings.Contains(string(b), "alice-book") {
		t.Fatal("DB isolation", string(b))
	}
	f.store.Close()
	// Ciphertext copied between tenants must not authenticate under the other key.
	av := filepath.Join(f.store.root, aid, "credentials")
	bv := filepath.Join(f.store.root, bid, "credentials")
	aliceVault, _ := os.ReadFile(av)
	bobVault, _ := os.ReadFile(bv)
	os.WriteFile(bv, aliceVault, 0600)
	if s, e := newTenantStore(context.Background(), f.cfg, f.creds, f.deps); e == nil {
		s.Close()
		t.Fatal("swapped vault decrypted")
	}
	os.WriteFile(bv, bobVault, 0600)
	f.start()
}

func TestOIDCLegacyOwnerFixtureIsExplicitAndPreserved(t *testing.T) {
	f := newMultiFixture(t)
	f.store.Close()
	// Create only local dummy legacy state through the existing legacy APIs.
	vault, e := connect.NewVault(f.cfg.Database+".credentials", f.creds.MasterKeyFile)
	if e != nil {
		t.Fatal(e)
	}
	m, e := connect.NewManager(vault, config.Credentials{}, connect.Factories{Amazon: f.deps.AmazonFactory})
	if e != nil {
		t.Fatal(e)
	}
	if e = m.SaveAmazon("legacy-cookie", "legacy-token"); e != nil {
		t.Fatal(e)
	}
	legacyHandler, e := connect.NewHandler("dummy-admin", m, connect.HTTPOptions{Registration: offlineRegistration{}})
	if e != nil {
		t.Fatal(e)
	}
	legacyReq := func(method, path, body, csrf string, c *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		legacyHandler.ServeHTTP(w, r)
		return w
	}
	w := legacyReq("POST", "/api/login", `{"token":"dummy-admin"}`, "", nil)
	c := w.Result().Cookies()[0]
	var login struct {
		CSRF string `json:"csrf_token"`
	}
	json.Unmarshal(w.Body.Bytes(), &login)
	w = legacyReq("POST", "/api/amazon/registration/start", `{"confirm_device_registration":true,"marketplace":"de"}`, login.CSRF, c)
	var tx struct {
		ID string `json:"transaction_id"`
	}
	json.Unmarshal(w.Body.Bytes(), &tx)
	w = legacyReq("POST", "/api/amazon/registration/complete", `{"transaction_id":"`+tx.ID+`","landing_url":"offline"}`, login.CSRF, c)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	before, _ := os.ReadFile(f.cfg.Database + ".credentials")
	f.start()
	owner, _ := f.login("owner")
	other, _ := f.login("other")
	if b := f.expect(200, "GET", "/api/connections", "", owner, ""); strings.Contains(string(b), "registered_unverified") {
		t.Fatal("first login claimed legacy")
	}
	f.store.Close()
	f.creds.Auth.LegacyOwnerSubject = "owner"
	f.start()
	owner, _ = f.login("owner")
	other, _ = f.login("other")
	if b := f.expect(200, "GET", "/api/connections", "", owner, ""); !strings.Contains(string(b), "registered_unverified") {
		t.Fatal("owner did not reuse legacy", string(b))
	}
	if b := f.expect(200, "GET", "/api/mappings", "", owner, ""); !strings.Contains(string(b), "global-do-not-import") {
		t.Fatal("owner static mappings", string(b))
	}
	if b := f.expect(200, "GET", "/api/connections", "", other, ""); strings.Contains(string(b), "registered_unverified") {
		t.Fatal("nonowner inherited")
	}
	after, _ := os.ReadFile(f.cfg.Database + ".credentials")
	if !bytes.Equal(before, after) {
		t.Fatal("legacy native vault rewritten on load")
	}
	if _, e := f.store.Resolve(connect.Principal{Issuer: "https://wrong-issuer.example", Subject: "owner"}); !errors.Is(e, errTenant) {
		t.Fatal("owner accepted under wrong issuer")
	}
	f.store.Close()
	f.creds.Auth.LegacyOwnerSubject = ""
	if s, e := newTenantStore(context.Background(), f.cfg, f.creds, f.deps); e == nil {
		s.Close()
		t.Fatal("unsetting an already assigned owner must fail closed")
	}
}

func TestOIDCRunReloadHealthAndCancellation(t *testing.T) {
	f := newMultiFixture(t)
	f.login("alice")
	f.login("bob")
	f.store.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listeners := make(chan net.Listener, 1)
	deps := f.deps
	deps.OIDCHTTPClient = f.idp.Server.Client()
	deps.Listen = func(string, string) (net.Listener, error) {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e == nil {
			listeners <- l
		}
		return l, e
	}
	done := make(chan error, 1)
	go func() { done <- Run(ctx, f.cfg, f.creds, false, deps) }()
	var listener net.Listener
	select {
	case listener = <-listeners:
	case e := <-done:
		t.Fatal("startup", e)
	case <-time.After(3 * time.Second):
		t.Fatal("startup timeout")
	}
	client := &http.Client{Timeout: time.Second}
	response, e := client.Get("http://" + listener.Addr().String() + "/health")
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.StatusCode)
	}
	cancel()
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown timeout")
	}
	if _, e = client.Get("http://" + listener.Addr().String() + "/health"); e == nil {
		t.Fatal("listener survived shutdown")
	}
	if _, e = os.Stat(f.cfg.Database); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("unassigned legacy DB was opened")
	}
	if e = Run(context.Background(), f.cfg, f.creds, true, deps); e == nil {
		t.Fatal("OIDC once silently acted on legacy state")
	}
}

func TestOIDCConcurrentProvisioningHasOneRuntime(t *testing.T) {
	f := newMultiFixture(t)
	var wg sync.WaitGroup
	results := make(chan *connect.Handler, 16)
	failures := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, e := f.store.Resolve(connect.Principal{Issuer: f.creds.Auth.Issuer, Subject: "same-subject"})
			if e != nil {
				failures <- e
			} else {
				results <- h
			}
		}()
	}
	wg.Wait()
	close(results)
	close(failures)
	for e := range failures {
		t.Fatal(e)
	}
	var first *connect.Handler
	for h := range results {
		if first == nil {
			first = h
		} else if first != h {
			t.Fatal("duplicate runtime")
		}
	}
	if len(f.store.runtimes) != 1 || len(f.store.registry.Users) != 1 {
		t.Fatal("duplicate provisioned tenant")
	}
}

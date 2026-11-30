package config

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type BookMapping struct {
	ID             string `json:"id"`
	ASIN           string `json:"asin"`
	KosyncDocument string `json:"kosync_document"`
}
type Config struct {
	Books           []BookMapping `json:"books"`
	Database        string        `json:"database"`
	Host            string        `json:"host"`
	Port            int           `json:"port"`
	IntervalSeconds int           `json:"interval_seconds"`
	APITokenEnv     string        `json:"api_token_env"`
	AmazonCookieEnv string        `json:"amazon_cookie_env"`
	AmazonTokenEnv  string        `json:"amazon_token_env"`
	KosyncURLEnv    string        `json:"kosync_url_env"`
	KosyncUserEnv   string        `json:"kosync_user_env"`
	KosyncKeyEnv    string        `json:"kosync_key_env"`
	// AllowContainerNetwork permits only an IPv4 wildcard bind behind an
	// explicitly configured HTTPS origin. Deployment must not publish the port.
	AllowContainerNetwork bool `json:"allow_container_network"`
}
type Credentials struct {
	APIToken, AmazonCookie, AmazonToken, KosyncURL, KosyncUser, KosyncKey, MasterKeyFile, PublicOrigin string
	Auth                                                                                               Auth
}

// NormalizePublicOrigin validates and canonicalizes an optional HTTPS origin.
func NormalizePublicOrigin(origin string) (string, error) {
	if origin == "" {
		return "", nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(origin, "#") {
		return "", errors.New("invalid public origin")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.Contains(host, "%") {
		return "", errors.New("invalid public origin")
	}
	if ip, e := netip.ParseAddr(host); e == nil {
		host = ip.String()
		if ip.Is6() {
			host = "[" + host + "]"
		}
	} else {
		if len(host) > 253 {
			return "", errors.New("invalid public origin")
		}
		for _, label := range strings.Split(host, ".") {
			if len(label) == 0 || len(label) > 63 || !originLabelRE.MatchString(label) {
				return "", errors.New("invalid public origin")
			}
		}
	}
	port := u.Port()
	if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("invalid public origin")
	}
	if port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return "", errors.New("invalid public origin")
		}
		if n != 443 {
			host = net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(n))
		}
	}
	return "https://" + host, nil
}

var originLabelRE = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$`)

var invalid = errors.New("invalid configuration")
var asinRE = regexp.MustCompile(`^[A-Za-z0-9]{10}$`)
var docRE = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func valid(s string) bool { return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 512 }

func validBindHost(host string, allowContainerNetwork bool) bool {
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Is4() && (ip.IsLoopback() || (allowContainerNetwork && ip.IsUnspecified()))
}

// ValidateHTTPBind keeps ordinary configurations loopback-only. Container bridge
// deployments must explicitly opt in to 0.0.0.0 and configure a valid HTTPS
// browser origin. This cannot detect Docker port publishing or host networking;
// those remain deployment invariants, not inferred from forwarded headers.
func (c Config) ValidateHTTPBind(publicOrigin string) error {
	if !validBindHost(c.Host, c.AllowContainerNetwork) {
		return errors.New("invalid HTTP bind configuration")
	}
	origin, err := NormalizePublicOrigin(publicOrigin)
	if err != nil || (c.Host == "0.0.0.0" && origin == "") {
		return errors.New("container HTTP bind requires a configured HTTPS origin")
	}
	return nil
}

func Load(path string) (Config, error) {
	var c Config
	f, e := os.Open(path)
	if e != nil {
		return c, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 256001))
	if e != nil {
		return c, e
	}
	if len(b) > 256000 || !utf8.Valid(b) {
		return c, invalid
	}
	// Inspect raw fields to distinguish missing, null and defaults.
	var obj map[string]json.RawMessage
	if json.Unmarshal(b, &obj) != nil || obj == nil {
		return c, invalid
	}
	allowed := map[string]bool{"books": true, "database": true, "host": true, "port": true, "interval_seconds": true, "api_token_env": true, "amazon_cookie_env": true, "amazon_token_env": true, "kosync_url_env": true, "kosync_user_env": true, "kosync_key_env": true, "allow_container_network": true}
	for k, v := range obj {
		if !allowed[k] || string(v) == "null" {
			return c, invalid
		}
	}
	raw, ok := obj["books"]
	if !ok {
		return c, invalid
	}
	var books []map[string]json.RawMessage
	if json.Unmarshal(raw, &books) != nil || books == nil || len(books) > 100 {
		return c, invalid
	}
	c.Books = make([]BookMapping, 0, len(books))
	seen := map[string]bool{}
	for _, m := range books {
		if len(m) != 3 || m["id"] == nil || m["asin"] == nil || m["kosync_document"] == nil {
			return Config{}, invalid
		}
		var x BookMapping
		bb, _ := json.Marshal(m)
		if json.Unmarshal(bb, &x) != nil || !valid(x.ID) || !valid(x.ASIN) || !valid(x.KosyncDocument) || !asinRE.MatchString(x.ASIN) || !docRE.MatchString(x.KosyncDocument) || seen[x.ID] {
			return Config{}, invalid
		}
		seen[x.ID] = true
		c.Books = append(c.Books, x)
	}
	c.Database = "observer.sqlite3"
	c.Host = "127.0.0.1"
	c.Port = 8765
	c.IntervalSeconds = 300
	c.APITokenEnv = "KINDLESYNCER_API_TOKEN"
	c.AmazonCookieEnv = "KINDLESYNCER_AMAZON_COOKIE"
	c.AmazonTokenEnv = "KINDLESYNCER_AMAZON_TOKEN"
	c.KosyncURLEnv = "KINDLESYNCER_KOSYNC_URL"
	c.KosyncUserEnv = "KINDLESYNCER_KOSYNC_USER"
	c.KosyncKeyEnv = "KINDLESYNCER_KOSYNC_KEY"
	delete(obj, "books")
	rest, _ := json.Marshal(obj)
	if json.Unmarshal(rest, &c) != nil {
		return Config{}, invalid
	}
	if !valid(c.Database) || !valid(c.Host) || !validBindHost(c.Host, c.AllowContainerNetwork) || c.Port < 1 || c.Port > 65535 || c.IntervalSeconds < 30 || c.IntervalSeconds > 86400 {
		return Config{}, invalid
	}
	for _, s := range []string{c.APITokenEnv, c.AmazonCookieEnv, c.AmazonTokenEnv, c.KosyncURLEnv, c.KosyncUserEnv, c.KosyncKeyEnv} {
		if !valid(s) {
			return Config{}, invalid
		}
	}
	return c, nil
}
func (c Config) Credentials(lookup func(string) (string, bool)) (Credentials, error) {
	var out Credentials
	if lookup == nil {
		lookup = os.LookupEnv
	}
	var err error
	out.Auth, err = LoadAuth(lookup)
	if err != nil {
		return Credentials{}, err
	}
	if out.Auth.Mode == "oidc" {
		out.MasterKeyFile, _ = lookup("KINDLESYNCER_MASTER_KEY_FILE")
		origin, _ := lookup("KINDLESYNCER_PUBLIC_ORIGIN")
		out.PublicOrigin, err = NormalizePublicOrigin(origin)
		if err != nil || out.PublicOrigin == "" || out.MasterKeyFile == "" {
			return Credentials{}, errors.New("OIDC requires HTTPS public origin and master key file")
		}
		if err = c.ValidateHTTPBind(out.PublicOrigin); err != nil {
			return Credentials{}, err
		}
		return out, nil
	}
	dest := []*string{&out.APIToken, &out.AmazonCookie, &out.AmazonToken, &out.KosyncURL, &out.KosyncUser, &out.KosyncKey}
	names := []string{c.APITokenEnv, c.AmazonCookieEnv, c.AmazonTokenEnv, c.KosyncURLEnv, c.KosyncUserEnv, c.KosyncKeyEnv}
	for i, n := range names {
		v, ok := lookup(n)
		if i == 0 && (!ok || v == "") {
			return Credentials{}, errors.New("missing required admin token environment variable")
		}
		*dest[i] = v
	}
	// Provider groups are optional for first-run setup, but partial environment
	// provisioning is rejected rather than silently ignored.
	if (out.AmazonCookie == "") != (out.AmazonToken == "") ||
		((out.KosyncURL != "" || out.KosyncUser != "" || out.KosyncKey != "") &&
			(out.KosyncURL == "" || out.KosyncUser == "" || out.KosyncKey == "")) {
		return Credentials{}, errors.New("incomplete provider environment credentials")
	}
	out.MasterKeyFile, _ = lookup("KINDLESYNCER_MASTER_KEY_FILE")
	origin, _ := lookup("KINDLESYNCER_PUBLIC_ORIGIN")
	out.PublicOrigin, err = NormalizePublicOrigin(origin)
	if err != nil {
		return Credentials{}, err
	}
	if c.Host == "0.0.0.0" {
		if err := c.ValidateHTTPBind(out.PublicOrigin); err != nil {
			return Credentials{}, err
		}
	}
	return out, nil
}

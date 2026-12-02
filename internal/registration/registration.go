// Package registration implements an experimental native Amazon device registration.
// It does not provide Cloud Reader access or establish that this profile works.
package registration

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The compatibility profile is based on Flyleaf's KindleDeviceAuth.swift and
// mkb79/Audible's login.py/register.py (see docs/NATIVE_REGISTRATION_CONTRACT.md).
// A2CZJZGLK2JJVM is an Audible iPhone type, not verified Kindle hardware.
// The changed KindleSyncer app/device names have not been verified with Amazon.
const deviceType = "A2CZJZGLK2JJVM"
const registerURL = "https://api.amazon.com/auth/register"
const maxBody = 1 << 20

type Doer interface {
	Do(*http.Request) (*http.Response, error)
}
type Client struct{ client Doer }
type Transaction struct {
	verifier, serial, clientID string
	marketplace                Marketplace
}

// String and GoString avoid exposing transaction secrets through formatted output.
func (Transaction) String() string   { return "[registration transaction]" }
func (Transaction) GoString() string { return "[registration transaction]" }

// Marketplace exposes only the bound closed identifier, never transaction secrets.
func (tx *Transaction) Marketplace() Marketplace {
	if tx != nil {
		if _, ok := profileFor(tx.marketplace); ok {
			return tx.marketplace
		}
	}
	return ""
}

// MarshalJSON rejects serialization rather than silently emitting an empty object.
func (*Transaction) MarshalJSON() ([]byte, error) {
	return nil, errors.New("registration transaction cannot be serialized")
}

type Credentials struct {
	ADPToken         string      `json:"adp_token"`
	DevicePrivateKey string      `json:"device_private_key"`
	AccessToken      string      `json:"access_token,omitempty"`
	RefreshToken     string      `json:"refresh_token,omitempty"`
	DeviceSerial     string      `json:"device_serial"`
	Marketplace      Marketplace `json:"marketplace,omitempty"`
}

// New constructs a client. An injected Doer must not follow redirects and must
// verify TLS; *http.Client values are copied and configured to reject redirects.
// A nil Doer uses Go's default TLS-verifying transport.
func New(client Doer) *Client {
	if client == nil {
		client = &http.Client{}
	}
	if hc, ok := client.(*http.Client); ok {
		if hc == nil {
			hc = &http.Client{}
		}
		copy := *hc
		copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &copy
	}
	return &Client{client: client}
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", failure(CodeInternal)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Begin preserves the original US-only package entry point.
func (c *Client) Begin() (*Transaction, string, error) {
	return c.BeginForMarketplace("")
}

// BeginForMarketplace binds a closed regional profile to an independent
// transaction. An absent marketplace defaults to US for existing clients.
func (c *Client) BeginForMarketplace(value string) (*Transaction, string, error) {
	marketplace, err := ParseMarketplace(value)
	if err != nil {
		return nil, "", err
	}
	p, _ := profileFor(marketplace)
	verifier, err := randomString(32)
	if err != nil {
		return nil, "", err
	}
	// Match the 32-uppercase-hex serial shape used by pinned Flyleaf
	// (42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6), with independent entropy.
	serialBytes := make([]byte, 16)
	if _, err := rand.Read(serialBytes); err != nil {
		return nil, "", failure(CodeInternal)
	}
	serial := strings.ToUpper(hex.EncodeToString(serialBytes))
	id := hex.EncodeToString([]byte(serial + "#" + deviceType))
	hash := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"openid.oa2.response_type": {"code"}, "openid.oa2.code_challenge_method": {"S256"},
		"openid.oa2.code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])},
		"openid.return_to":          {"https://" + p.host + "/ap/maplanding"}, "openid.assoc_handle": {p.associationHandle},
		"openid.identity": {"http://specs.openid.net/auth/2.0/identifier_select"}, "openid.claimed_id": {"http://specs.openid.net/auth/2.0/identifier_select"},
		"pageId": {"amzn_audible_ios"}, "accountStatusPolicy": {"P1"}, "openid.mode": {"checkid_setup"},
		"openid.ns.oa2": {"http://www.amazon.com/ap/ext/oauth/2"}, "openid.oa2.client_id": {"device:" + id},
		"openid.ns.pape": {"http://specs.openid.net/extensions/pape/1.0"}, "marketPlaceId": {p.marketplaceID},
		"openid.oa2.scope": {"device_auth_access"}, "forceMobileLayout": {"true"}, "openid.ns": {"http://specs.openid.net/auth/2.0"}, "openid.pape.max_auth_age": {"0"},
	}
	return &Transaction{verifier: verifier, serial: serial, clientID: id, marketplace: marketplace}, "https://" + p.host + "/ap/signin?" + q.Encode(), nil
}

func landingCode(s string, p profile) (string, error) {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.RawFragment != "" || strings.Contains(s, "#") || u.Opaque != "" {
		return "", failure(CodeInvalidLandingURL)
	}
	if u.Host != p.host {
		switch u.Host {
		case "www.amazon.com", "www.amazon.de":
			return "", failure(CodeMarketplaceMismatch)
		case "www.amazon.co.uk", "www.amazon.fr", "www.amazon.it", "www.amazon.es", "www.amazon.co.jp", "www.amazon.ca", "www.amazon.com.au", "www.amazon.in", "www.amazon.com.br", "www.amazon.com.mx":
			return "", failure(CodeUnsupportedMarketplace)
		default:
			return "", failure(CodeWrongHost)
		}
	}
	if u.EscapedPath() != "/ap/maplanding" {
		return "", failure(CodeWrongPath)
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", failure(CodeInvalidLandingURL)
	}
	for _, values := range q {
		if len(values) > 1 {
			return "", failure(CodeDuplicateParameter)
		}
	}
	codes := q["openid.oa2.authorization_code"]
	if len(codes) == 0 || strings.TrimSpace(codes[0]) == "" {
		return "", failure(CodeMissingCode)
	}
	return codes[0], nil
}

// Complete exchanges a pasted landing URL for validated native credentials.
// Transaction lifetime, session binding and single-use enforcement belong to the caller.
func (c *Client) Complete(ctx context.Context, tx *Transaction, landingURL string) (*Credentials, error) {
	if c == nil || c.client == nil || ctx == nil || tx == nil || tx.verifier == "" || tx.serial == "" || tx.clientID == "" {
		return nil, failure(CodeInvalidTransaction)
	}
	p, ok := profileFor(tx.marketplace)
	if !ok {
		return nil, failure(CodeInvalidTransaction)
	}
	code, err := landingCode(landingURL, p)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"requested_token_type": []string{"bearer", "mac_dms", "website_cookies", "store_authentication_cookie"},
		"cookies":              map[string]any{"website_cookies": []string{}, "domain": p.cookieDomain},
		"registration_data":    map[string]string{"domain": "Device", "app_version": "3.56.2", "device_serial": tx.serial, "device_type": deviceType, "device_name": "KindleSyncer (experimental)", "os_version": "15.0.0", "software_version": "35602678", "device_model": "iPhone", "app_name": "KindleSyncer"},
		"auth_data":            map[string]string{"client_id": tx.clientID, "authorization_code": code, "code_verifier": tx.verifier, "code_algorithm": "SHA-256", "client_domain": "DeviceLegacy"},
		"requested_extensions": []string{"device_info", "customer_info"},
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, failure(CodeInternal)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.registerURL, bytes.NewReader(data))
	if err != nil {
		return nil, failure(CodeInternal)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return nil, requestFailure(ctx, err)
	}
	if resp == nil || resp.Body == nil {
		return nil, failure(CodeMalformedResponse)
	}
	defer resp.Body.Close()
	if ctx.Err() != nil {
		return nil, PublicError(ctx.Err())
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, &Error{code: CodeRedirect, upstreamStatus: resp.StatusCode}
	}
	if resp.Request != nil && (resp.Request.URL == nil || resp.Request.URL.String() != p.registerURL) {
		return nil, failure(CodeRedirect)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &Error{code: CodeUpstreamRejected, upstreamStatus: resp.StatusCode, upstreamReason: classifyUpstreamReason(resp.Body)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, requestFailure(ctx, err)
	}
	if len(body) > maxBody {
		return nil, failure(CodeOversizedResponse)
	}
	if ctx.Err() != nil {
		return nil, PublicError(ctx.Err())
	}
	var result struct {
		Error    json.RawMessage `json:"error"`
		Response struct {
			Error   json.RawMessage `json:"error"`
			Success struct {
				Tokens struct {
					Mac struct {
						ADPToken         string `json:"adp_token"`
						DevicePrivateKey string `json:"device_private_key"`
					} `json:"mac_dms"`
					Bearer struct {
						AccessToken  string `json:"access_token"`
						RefreshToken string `json:"refresh_token"`
					} `json:"bearer"`
				} `json:"tokens"`
			} `json:"success"`
		} `json:"response"`
	}
	if json.Unmarshal(body, &result) != nil {
		return nil, failure(CodeMalformedResponse)
	}
	for _, envelope := range []json.RawMessage{result.Error, result.Response.Error} {
		if len(envelope) > 0 && string(envelope) != "null" {
			return nil, failure(CodeAmazonError)
		}
	}
	mac := result.Response.Success.Tokens.Mac
	if strings.TrimSpace(mac.ADPToken) == "" || strings.TrimSpace(mac.DevicePrivateKey) == "" {
		return nil, failure(CodeMissingCredentials)
	}
	if !validRSAKey(mac.DevicePrivateKey) {
		return nil, failure(CodeInvalidPrivateKey)
	}
	bearer := result.Response.Success.Tokens.Bearer
	return &Credentials{ADPToken: mac.ADPToken, DevicePrivateKey: mac.DevicePrivateKey, AccessToken: bearer.AccessToken, RefreshToken: bearer.RefreshToken, DeviceSerial: tx.serial, Marketplace: p.marketplace}, nil
}

// uniqueJSONKeys checks every object, including those in ignored fields. The
// bounded recursion prevents deeply nested input from exhausting the stack;
// decoded keys are kept only during this in-memory validation.
func uniqueJSONKeys(body []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var value func(int) bool
	value = func(depth int) bool {
		if depth > 128 {
			return false
		}
		token, err := dec.Token()
		if err != nil {
			return false
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return true
		}
		switch delim {
		case '{':
			keys := make(map[string]struct{})
			for dec.More() {
				keyToken, err := dec.Token()
				key, ok := keyToken.(string)
				if err != nil || !ok {
					return false
				}
				if _, exists := keys[key]; exists {
					return false
				}
				keys[key] = struct{}{}
				if !value(depth + 1) {
					return false
				}
			}
			end, err := dec.Token()
			return err == nil && end == json.Delim('}')
		case '[':
			for dec.More() {
				if !value(depth + 1) {
					return false
				}
			}
			end, err := dec.Token()
			return err == nil && end == json.Delim(']')
		default:
			return false
		}
	}
	return value(0)
}

// classifyUpstreamReason inspects only fixed schema locations and never retains
// external text. Duplicate keys anywhere in the JSON fail closed.
func classifyUpstreamReason(r io.Reader) UpstreamReason {
	body, err := io.ReadAll(io.LimitReader(r, (16<<10)+1))
	if err != nil || len(body) > 16<<10 || !json.Valid(body) || !uniqueJSONKeys(body) {
		return ReasonUnknown
	}
	object := func(raw json.RawMessage) (map[string]json.RawMessage, bool) {
		dec := json.NewDecoder(bytes.NewReader(raw))
		t, err := dec.Token()
		if err != nil || t != json.Delim('{') {
			return nil, false
		}
		m := make(map[string]json.RawMessage)
		for dec.More() {
			t, err = dec.Token()
			if err != nil {
				return nil, false
			}
			key, ok := t.(string)
			if !ok {
				return nil, false
			}
			if _, exists := m[key]; exists {
				return nil, false
			}
			var value json.RawMessage
			if dec.Decode(&value) != nil {
				return nil, false
			}
			m[key] = value
		}
		_, err = dec.Token()
		return m, err == nil
	}
	root, ok := object(body)
	if !ok {
		return ReasonUnknown
	}
	type candidate struct {
		raw               json.RawMessage
		responseErrorCode bool
	}
	var candidates []candidate
	if v, exists := root["error_code"]; exists {
		candidates = append(candidates, candidate{raw: v})
	}
	if v, exists := root["error"]; exists {
		if len(v) > 0 && v[0] == '{' {
			m, ok := object(v)
			if !ok {
				return ReasonUnknown
			}
			if c, exists := m["code"]; exists {
				candidates = append(candidates, candidate{raw: c})
			}
		} else {
			candidates = append(candidates, candidate{raw: v})
		}
	}
	if v, exists := root["response"]; exists && len(v) > 0 && v[0] == '{' {
		m, ok := object(v)
		if !ok {
			return ReasonUnknown
		}
		if e, exists := m["error"]; exists && len(e) > 0 && e[0] == '{' {
			n, ok := object(e)
			if !ok {
				return ReasonUnknown
			}
			if c, exists := n["code"]; exists {
				candidates = append(candidates, candidate{raw: c, responseErrorCode: true})
			}
		}
	}
	reason := ReasonUnknown
	for _, c := range candidates {
		var value string
		if json.Unmarshal(c.raw, &value) != nil {
			return ReasonUnknown
		}
		next := oauthReason(UpstreamReason(value))
		if c.responseErrorCode && value == "InvalidToken" {
			next = ReasonAmazonInvalidToken
		}
		if next == ReasonUnknown || (reason != ReasonUnknown && reason != next) {
			return ReasonUnknown
		}
		reason = next
	}
	return reason
}

// maxPrivateKey bounds parsing separately from the response limit, allowing RSA
// keys far larger than normal device keys without unbounded ASN.1 work.
const maxPrivateKey = 64 << 10

func validRSAKey(s string) bool {
	_, err := ParseDevicePrivateKey(s)
	return err == nil
}

// ParseDevicePrivateKey parses a bounded, complete RSA device key.
func ParseDevicePrivateKey(s string) (*rsa.PrivateKey, error) {
	invalid := errors.New("invalid device private key")
	if len(s) > maxPrivateKey {
		return nil, invalid
	}
	s = strings.TrimSpace(s)
	var der []byte
	var pemType string
	if strings.HasPrefix(s, "-----BEGIN ") {
		block, rest := pem.Decode([]byte(s))
		if block == nil || len(bytes.TrimSpace(rest)) != 0 || len(block.Headers) != 0 || (block.Type != "RSA PRIVATE KEY" && block.Type != "PRIVATE KEY") {
			return nil, invalid
		}
		// pem.Decode searches past malformed blocks. Require the decoded
		// block to be the only BEGIN marker and anchored at the input start,
		// so a malformed prefix cannot be silently skipped.
		if strings.Count(s, "-----BEGIN ") != 1 || !strings.HasPrefix(s, "-----BEGIN "+block.Type+"-----") {
			return nil, invalid
		}
		der = block.Bytes
		pemType = block.Type
	} else {
		// Pinned Flyleaf's ADPSigner.swift also accepts bare base64 DER.
		// Use standard padded base64, not URL-safe base64, and reject
		// internal whitespace rather than silently combining input.
		if strings.ContainsAny(s, " \t\r\n") {
			return nil, invalid
		}
		var err error
		der, err = base64.StdEncoding.Strict().DecodeString(s)
		if err != nil {
			return nil, invalid
		}
	}
	// ParsePKCS8PrivateKey does not reject bytes after the outer ASN.1
	// sequence. Require exactly one complete DER object for either encoding;
	// otherwise a concatenated key or trailing garbage can be silently ignored.
	var object asn1.RawValue
	rest, err := asn1.Unmarshal(der, &object)
	if err != nil || len(rest) != 0 || object.Class != asn1.ClassUniversal || object.Tag != asn1.TagSequence || !object.IsCompound {
		return nil, invalid
	}
	if pemType != "PRIVATE KEY" {
		if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
			if key.Validate() != nil {
				return nil, invalid
			}
			return key, nil
		}
		if pemType == "RSA PRIVATE KEY" {
			return nil, invalid
		}
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, invalid
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok || key.Validate() != nil {
		return nil, invalid
	}
	return key, nil
}

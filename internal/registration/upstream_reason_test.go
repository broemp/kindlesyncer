package registration

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type brokenReasonReader struct{}

func (brokenReasonReader) Read([]byte) (int, error) { return 0, errors.New("credential-secret") }

func TestUpstreamReasonClassifier(t *testing.T) {
	for _, code := range []string{"invalid_grant", "invalid_client", "invalid_request", "invalid_scope", "unauthorized_client", "unsupported_grant_type", "access_denied"} {
		for _, pattern := range []string{`{"error":%q}`, `{"error":{"code":%q}}`, `{"response":{"error":{"code":%q}}}`, `{"error_code":%q}`} {
			if got := classifyUpstreamReason(strings.NewReader(fmt.Sprintf(pattern, code))); got != UpstreamReason(code) {
				t.Fatal("recognized code not classified")
			}
		}
	}
	for _, body := range []string{
		`{"error":"credential-secret"}`, `{"error":"invalid_grant credential-secret"}`, `{"error":"invalid_grant\ncredential-secret"}`,
		`{"message":"invalid_grant","error_description":"credential-secret"}`, `{"other":{"error":"invalid_grant"}}`,
		`{"error":"invalid_grant","error_code":"invalid_client"}`, `{"error":"invalid_grant","error":"invalid_client"}`,
		`{"error":"invalid_grant","error_code":"credential-secret"}`, `{"error":"invalid_grant"} {}`, `not json credential-secret`,
		`{"error":"invalid_grant","message":"` + strings.Repeat("x", 16<<10) + `"}`,
	} {
		if got := classifyUpstreamReason(strings.NewReader(body)); got != ReasonUnknown {
			t.Fatal("unsafe or ambiguous input classified")
		}
	}
	if got := classifyUpstreamReason(brokenReasonReader{}); got != ReasonUnknown {
		t.Fatal("read error classified")
	}
	if got := classifyUpstreamReason(io.MultiReader(strings.NewReader(`{"error":"invalid_grant"}`), brokenReasonReader{})); got != ReasonUnknown {
		t.Fatal("partial read error classified")
	}
}

func TestAmazonInvalidTokenReason(t *testing.T) {
	cases := []struct {
		name, body string
		want       UpstreamReason
	}{
		{"exact", `{"response":{"error":{"code":"InvalidToken","message":"credential-secret"}}}`, ReasonAmazonInvalidToken},
		{"root string", `{"error":"InvalidToken"}`, ReasonUnknown},
		{"root object", `{"error":{"code":"InvalidToken"}}`, ReasonUnknown},
		{"root error code", `{"error_code":"InvalidToken"}`, ReasonUnknown},
		{"other path", `{"other":{"response":{"error":{"code":"InvalidToken"}}}}`, ReasonUnknown},
		{"case", `{"response":{"error":{"code":"invalidtoken"}}}`, ReasonUnknown},
		{"space", `{"response":{"error":{"code":" InvalidToken"}}}`, ReasonUnknown},
		{"prefix", `{"response":{"error":{"code":"xInvalidToken"}}}`, ReasonUnknown},
		{"suffix", `{"response":{"error":{"code":"InvalidTokenx"}}}`, ReasonUnknown},
		{"newline", `{"response":{"error":{"code":"InvalidToken\n"}}}`, ReasonUnknown},
		{"secret", `{"response":{"error":{"code":"credential-secret"}}}`, ReasonUnknown},
		{"local label not upstream", `{"response":{"error":{"code":"amazon_invalid_token"}}}`, ReasonUnknown},
		{"mixed oauth", `{"error":"invalid_grant","response":{"error":{"code":"InvalidToken"}}}`, ReasonUnknown},
		{"mixed unknown", `{"error_code":"credential-secret","response":{"error":{"code":"InvalidToken"}}}`, ReasonUnknown},
		{"duplicate", `{"response":{"error":{"code":"InvalidToken","code":"InvalidToken"}}}`, ReasonUnknown},
		{"ignored duplicate", `{"response":{"error":{"code":"InvalidToken"}},"extra":{"x":1,"x":2}}`, ReasonUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := New(doerFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			}))
			tx, _, err := client.Begin()
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Complete(context.Background(), tx, landing)
			d := PublicError(err)
			if d.Code() != CodeUpstreamRejected || d.HTTPStatus() != 502 || d.UpstreamHTTPStatus() != 400 || d.UpstreamReason() != tc.want || strings.Contains(d.Error(), "credential-secret") || !strings.Contains(d.Error(), "check Amazon account device management") {
				t.Fatal("incorrect or unsafe diagnostic")
			}
		})
	}
}

func TestUpstreamReasonGlobalDuplicateKeys(t *testing.T) {
	cases := []struct {
		name, body string
		want       UpstreamReason
	}{
		{"ignored object", `{"error":"invalid_grant","extra":{"x":1,"x":2}}`, ReasonUnknown},
		{"ignored array", `{"error":"invalid_grant","extra":[{"x":1,"x":2}]}`, ReasonUnknown},
		{"nested arrays", `{"error":"invalid_grant","extra":[[{"x":1,"x":2}]]}`, ReasonUnknown},
		{"candidate object", `{"error":{"code":"invalid_grant","extra":{"x":1,"x":2}}}`, ReasonUnknown},
		{"response object", `{"response":{"error":{"code":"invalid_grant"},"extra":[{"x":1,"x":2}]}}`, ReasonUnknown},
		{"nested candidate", `{"response":{"error":{"code":"invalid_grant","extra":{"x":1,"x":2}}}}`, ReasonUnknown},
		{"escaped duplicate", `{"error":"invalid_grant","extra":{"x":1,"\u0078":2}}`, ReasonUnknown},
		{"unique ignored", `{"error":"invalid_grant","extra":[{"x":1},{"x":2}],"other":{"x":3}}`, "invalid_grant"},
		{"excess depth", `{"error":"invalid_grant","extra":` + strings.Repeat("[", 150) + `0` + strings.Repeat("]", 150) + `}`, ReasonUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := New(doerFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			}))
			tx, _, err := client.Begin()
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Complete(context.Background(), tx, landing)
			d := PublicError(err)
			if d.Code() != CodeUpstreamRejected || d.HTTPStatus() != 502 || d.UpstreamHTTPStatus() != 400 || d.UpstreamReason() != tc.want {
				t.Fatal("unexpected classification or HTTP status")
			}
		})
	}
}

func TestNon200ReasonReadFailurePreservesStatus(t *testing.T) {
	client := New(doerFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 400, Body: failingBody{errors.New("credential-secret")}}, nil
	}))
	tx, _, err := client.Begin()
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Complete(context.Background(), tx, landing)
	d := PublicError(err)
	if d.Code() != CodeUpstreamRejected || d.HTTPStatus() != 502 || d.UpstreamHTTPStatus() != 400 || d.UpstreamReason() != ReasonUnknown || strings.Contains(d.Error(), "credential-secret") {
		t.Fatal("read failure changed status or leaked")
	}
}

func TestReasonPublicErrorSanitizes(t *testing.T) {
	for _, reason := range []UpstreamReason{"invalid_grant", ReasonAmazonInvalidToken, "InvalidToken", "credential-secret"} {
		err := PublicError(fmt.Errorf("credential-secret: %w", &Error{code: CodeUpstreamRejected, upstreamStatus: 400, upstreamReason: reason}))
		if err.UpstreamReason() != safeReason(reason) || err.UpstreamHTTPStatus() != 400 || err.Code() != CodeUpstreamRejected || strings.Contains(err.Error(), "credential-secret") {
			t.Fatal("unsafe public error")
		}
	}
}

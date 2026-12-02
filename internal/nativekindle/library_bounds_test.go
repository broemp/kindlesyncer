package nativekindle

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"kindlesyncer/internal/registration"
)

const exchangeFixture = `{"response":{"tokens":{"cookies":{".amazon.com":[{"Name":"session-id","Value":"fresh"}]}}}}`

func TestLibraryStageFailures(t *testing.T) {
	for _, target := range []int{0, 1, 2} {
		t.Run(string(rune('0'+target)), func(t *testing.T) {
			calls := 0
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				step := calls
				calls++
				if step == target {
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://evil.invalid/"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
				}
				if step == 0 {
					return response(200, exchangeFixture), nil
				}
				return response(200, `csrfToken:"abcde"`), nil
			})
			c, _ := NewLibrary(&registration.Credentials{RefreshToken: "secret"}, &http.Client{Transport: transport}, nil)
			_, err := c.ReadLibrary(context.Background())
			if err == nil || err.Error() != string(LibraryRedirectRejected) || calls != target+1 {
				t.Fatalf("redirect error=%v calls=%d", err, calls)
			}
		})
	}
}
func TestLibraryFallbackAndBounds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		html  string
		count int
		code  LibraryCode
	}{
		{"missing csrf", "normal", 4, LibraryUnsupportedResponse},
		{"html limit", strings.Repeat("a", (2<<20)+1), 2, LibraryUnsupportedResponse},
		{"html challenge", "captcha", 2, LibraryChallenge},
		{"sign in", "<html>ap/signin</html>", 2, LibraryUnauthorized},
		{"oversized csrf", `csrfToken:"` + strings.Repeat("x", 4097) + `"`, 2, LibraryUnsupportedResponse},
		{"invalid utf8", string([]byte{0xff}), 2, LibraryUnsupportedResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c, _ := NewLibrary(&registration.Credentials{RefreshToken: "secret"}, doerFunc(func(*http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return response(200, exchangeFixture), nil
				}
				return response(200, tc.html), nil
			}), nil)
			_, err := c.ReadLibrary(context.Background())
			if err == nil || err.Error() != string(tc.code) || calls != tc.count {
				t.Fatalf("error=%v calls=%d", err, calls)
			}
		})
	}
	calls := 0
	c, _ := NewLibrary(&registration.Credentials{RefreshToken: "secret"}, doerFunc(func(*http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return response(200, strings.Repeat(" ", (4<<20)+1)), nil
		}
		t.Fatal("unexpected request")
		return nil, nil
	}), nil)
	_, err := c.ReadLibrary(context.Background())
	if err == nil || err.Error() != string(LibraryUnsupportedResponse) {
		t.Fatal(err)
	}
}
func TestLibraryEmptySerialization(t *testing.T) {
	b, err := parseLibrary([]byte(`{"items":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(LibraryResult{Books: b})
	if err != nil || !strings.Contains(string(out), `"books":[]`) {
		t.Fatal("books must be an array")
	}
}

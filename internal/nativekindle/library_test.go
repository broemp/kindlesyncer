package nativekindle

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/registration"

	"github.com/dop251/goja/parser"
)

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func TestLibraryParserSourceMapDisabled(t *testing.T) {
	calls := 0
	loader := parser.WithSourceMapLoader(func(string) ([]byte, error) { calls++; return nil, fmt.Errorf("must not load") })
	for _, suffix := range []string{"file:///etc/passwd", "https://example.invalid/map", "relative.map"} {
		_, err := csrfParse("var csrfToken='global-token';\n//# sourceMappingURL="+suffix, loader)
		if err != nil || calls != 0 {
			t.Fatal("source map loader invoked or parse failed")
		}
	}
}

func TestLibraryASTBounds(t *testing.T) {
	if !csrfParseBounds(`var csrfToken="global-token";`) {
		t.Fatal("ordinary script rejected")
	}
	for _, s := range []string{
		strings.Repeat("a", 32<<10+1),
		strings.Repeat("a ", 513),
		strings.Repeat("!", 1025),
		strings.Repeat("(", 129),
		strings.Repeat("é ", 513),
		strings.Repeat("if\u2028", 513),
	} {
		if csrfParseBounds(s) {
			t.Fatal("excessive source accepted")
		}
	}
	many := strings.Repeat(`<script>var csrfToken="global-token";</script>`, 17)
	if _, err := selectLibraryCSRF(many); err == nil {
		t.Fatal("candidate count accepted")
	}
	oversized := `<script>/*` + strings.Repeat("a", 32<<10) + `*/var csrfToken="global-token";</script>`
	if _, err := selectLibraryCSRF(oversized); err == nil {
		t.Fatal("oversized candidate accepted")
	}
	large := `<script>/*` + strings.Repeat("a", 30<<10) + `*/var csrfToken="global-token";</script>`
	if _, err := selectLibraryCSRF(strings.Repeat(large, 5)); err == nil {
		t.Fatal("aggregate candidate bytes accepted")
	}
}

func TestLibraryPunctuationHeavyCandidate(t *testing.T) {
	// Synthetic comment reproduces the observed punctuation budget class;
	// it contains no provider text or values.
	page := `<script>/*` + strings.Repeat("!", 798) + `*/var csrfToken="synthetic-token";</script>`
	got, err := selectLibraryCSRF(page)
	if err != nil || got != "synthetic-token" {
		t.Fatal("bounded punctuation-heavy candidate rejected")
	}
	// Exercise the parser at the upper bound with a deeply chained unary expression.
	unary := strings.Repeat("!", 1023) + "x;"
	if !csrfParseBounds(unary) {
		t.Fatal("upper-bound expression rejected")
	}
	if _, err := csrfParse(unary); err != nil {
		t.Fatal("bounded unary expression rejected")
	}
}

func TestLibraryStaticCSRFSelection(t *testing.T) {
	for _, tc := range []struct {
		name, page, want string
		reject           bool
	}{
		{"property decoys", `<script>config={csrfToken:"decoy-one"}; var csrfToken="global-token"; other={csrfToken:"decoy-two"};</script>`, "global-token", false},
		{"reordered", `<script>other={csrfToken:"decoy-two"};</script><script>var csrfToken='global-token';</script><script>config={csrfToken:"decoy-one"}</script>`, "global-token", false},
		{"contexts", `<!-- <script>var csrfToken="comment-token"</script> --><div>csrfToken="html-token"</div><script src="x">var csrfToken="external-token"</script><script type="module">var csrfToken="module-token"</script><script>/* var csrfToken="comment-token"; */ var s='var csrfToken="string-token"'; var csrfToken="global-token";</script>`, "global-token", false},
		{"nested", `<script>function f(){var csrfToken="nested-token"}; var csrfToken="global-token";</script>`, "global-token", false},
		{"conflict declarations", `<script>var csrfToken="first-token"; var csrfToken="second-token";</script>`, "", true},
		{"conflict assignment", `<script>var csrfToken="first-token"; window.csrfToken="second-token";</script>`, "", true},
		{"same declaration", `<script>var csrfToken="same-token"; var csrfToken="same-token";</script>`, "same-token", false},
		{"ambiguous fallback", `<script>x={csrfToken:"first-token", other:{csrfToken:"second-token"}}</script>`, "", true},
		{"fallback", `csrfToken="fallback-token"`, "fallback-token", false},
		{"input fallback", `<input name="csrfToken" value="fallback-token">`, "fallback-token", false},
		{"excluded contexts", `<!-- csrfToken="comment-token" --><div>csrfToken="html-token"</div><script type="module">var csrfToken="module-token"</script>`, "", false},
		{"escaped declaration", `<script>var csrfToken="escaped\\token";</script>`, "", true},
		{"dynamic declaration", `<script>var csrfToken="static-part" + suffix;</script>`, "", true},
		{"regex decoy", `<script>var r=/var csrfToken="regex-token"/; var csrfToken="global-token";</script>`, "global-token", false},
		{"style decoy", `<style>var csrfToken="style-token"</style><script>var csrfToken="global-token";</script>`, "global-token", false},
		{"unicode before markup", strings.Repeat("\u212a", 20) + `<script>var csrfToken="global-token";</script>`, "global-token", false},
		{"unicode comment separator", "<script>var csrfToken=\"first-token\";// comment\u2028csrfToken=\"second-token\";</script>", "", true},
		{"unicode paragraph separator", "<script>var csrfToken=\"first-token\";// comment\u2029csrfToken=\"second-token\";</script>", "", true},
		{"regex after control", `<script>if(true) /;var csrfToken="regex-token";x/.test("");</script><script>var csrfToken="global-token";</script>`, "global-token", false},
		{"regex only", `<script>if(true) /;var csrfToken="regex-token";x/.test("");</script>`, "", false},
		{"short conflict", `<script>var csrfToken="valid-token";csrfToken="x";</script>`, "", true},
		{"short declaration", `<script>var csrfToken="x"; other={csrfToken:"valid-token"};</script>`, "", true},
		{"quoted module attribute", `<script data-note=" type='text/javascript'" type="module">var csrfToken="module-token";</script>`, "", false},
		{"inert template", `<template><script>var csrfToken="template-token";</script></template><script>var csrfToken="global-token";</script>`, "global-token", false},
		{"raw close delimiter", `<script>var s="</scripture>"; var csrfToken="global-token";</script>`, "global-token", false},
		{"asi", "<script>var csrfToken=\"global-token\"\nvar unrelated=1;</script>", "global-token", false},
		{"unrelated template", "<script>const x=`hello${1}`;</script><script>var csrfToken='global-token';</script>", "global-token", false},
		{"template string decoy", "<script>var x=`var csrfToken=\"decoy-token\"`; var csrfToken='global-token';</script>", "global-token", false},
		{"template executable write", "<script>var csrfToken='global-token';var x=`hi${csrfToken='other-token'}`;</script>", "", true},
		{"escaped identifier", `<script>var csrf\u0054oken="global-token";</script>`, "global-token", false},
		{"dynamic assignment", `<script>var csrfToken="global-token";csrfToken=other;</script>`, "", true},
		{"compound assignment", `<script>var csrfToken="global-token";csrfToken+="other";</script>`, "", true},
		{"block assignment conflict", `<script>var csrfToken="global-token";if(true){csrfToken="other-token";}</script>`, "", true},
		{"for assignment", `<script>var csrfToken="global-token";for(csrfToken of values){}</script>`, "", true},
		{"destructuring write", `<script>var csrfToken="global-token";({csrfToken}=other);</script>`, "", true},
		{"array default write", `<script>var csrfToken="global-token";[csrfToken="global-token"]=["other-token"];</script>`, "", true},
		{"object default write", `<script>var csrfToken="global-token";({key:csrfToken="global-token"}={key:"other-token"});</script>`, "", true},
		{"declaration array default", `<script>var [csrfToken="global-token"]=["other-token"];obj={csrfToken:"fallback-token"};</script>`, "", true},
		{"declaration object default", `<script>var {key:csrfToken="global-token"}={key:"other-token"};obj={csrfToken:"fallback-token"};</script>`, "", true},
		{"unrelated pattern default", `<script>var csrfToken="global-token";[other="value"]=["another"];</script>`, "global-token", false},
		{"destructuring declaration", `<script>var {csrfToken}=other;obj={csrfToken:"fallback-token"};</script>`, "", true},
		{"function binding", `<script>var csrfToken="global-token";function csrfToken(){}</script>`, "", true},
		{"escaped window property", `<script>var csrfToken="global-token";window["csrf\u0054oken"]="other-token";</script>`, "", true},
		{"function local ignored", `<script>var csrfToken="global-token";function f(){var csrfToken="local-token";}</script>`, "global-token", false},
		{"uncalled arrow write ignored", `<script>var csrfToken="global-token";const f=()=>{window.csrfToken="other-token"};</script>`, "global-token", false},
		{"arrow iife write", `<script>var csrfToken="global-token";(()=>{window.csrfToken="other-token";})();</script>`, "", true},
		{"wrapped function iife write", `<script>var csrfToken="global-token";(((function(){csrfToken="other-token"})))();</script>`, "", true},
		{"iife parameter default write", `<script>var csrfToken="global-token";((x=(window.csrfToken="other-token"))=>x)();</script>`, "", true},
		{"iife destructuring write", `<script>var csrfToken="global-token";(()=>{[csrfToken="global-token"]=["other-token"]})();</script>`, "", true},
		{"benign iife local", `<script>var csrfToken="global-token";(()=>{var csrfToken="local-token";return csrfToken})();</script>`, "global-token", false},
		{"benign ordinary call", `<script>var csrfToken="global-token";regularCall("not-a-write");</script>`, "global-token", false},
		{"uncalled nested function in iife", `<script>var csrfToken="global-token";(()=>{function later(){window.csrfToken="other-token"}})();</script>`, "global-token", false},
		{"nested iife write", `<script>var csrfToken="global-token";(()=>{(()=>{csrfToken="other-token"})()})();</script>`, "", true},
		{"unrelated unsupported syntax skipped", `<script>this is not valid javascript ???</script><script>var csrfToken="global-token";</script>`, "global-token", false},
		{"relevant invalid syntax rejected", `<script>var csrfToken="global-token"; ???</script>`, "", true},
		{"xmp decoy", `<xmp><script>var csrfToken="fake-token";</script></xmp><script>var csrfToken="global-token";</script>`, "global-token", false},
		{"unicode mime decoy", `<script type="text/javascrİpt">var csrfToken="fake-token";</script><script>var csrfToken="global-token";</script>`, "global-token", false},
		{"nonbreaking space mime", "<script type=\"\u00a0\">var csrfToken='fake-token';</script><script>var csrfToken='global-token';</script>", "global-token", false},
		{"nonbreaking padding mime", "<script type=\"\u00a0text/javascript\u00a0\">var csrfToken='fake-token';</script><script>var csrfToken='global-token';</script>", "global-token", false},
		{"unicode tag name", `<scrİpt>var csrfToken="fake-token";</scrİpt><script>var csrfToken="global-token";</script>`, "global-token", false},
		{"invalid tag whitespace", `< script>var csrfToken="fake-token";</script><script>var csrfToken="global-token";</script>`, "global-token", false},
		{"ascii mixed case mime", "<ScRiPt TYPE=\" \tTeXt/JaVaScRiPt \r\n\">var csrfToken='global-token';</ScRiPt>", "global-token", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectLibraryCSRF(tc.page)
			if (err != nil) != tc.reject || got != tc.want {
				t.Fatalf("selection mismatch: error=%v", err)
			}
		})
	}
}

func TestLibraryNestedFalsePrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		valid       bool
	}{
		{"approved", `{"success":true,"GetContentOwnershipData":{"success":false,"items":[{"asin":"id","title":"title"}]}}`, true},
		{"root missing", `{"GetContentOwnershipData":{"success":false,"items":[{"asin":"id"}]}}`, false},
		{"root false", `{"success":false,"GetContentOwnershipData":{"success":false,"items":[{"asin":"id"}]}}`, false},
		{"root malformed", `{"success":"true","GetContentOwnershipData":{"success":false,"items":[{"asin":"id"}]}}`, false},
		{"nested malformed", `{"success":true,"GetContentOwnershipData":{"success":"false","items":[{"asin":"id"}]}}`, false},
		{"empty", `{"success":true,"GetContentOwnershipData":{"success":false,"items":[]}}`, false},
		{"missing", `{"success":true,"GetContentOwnershipData":{"success":false}}`, false},
		{"bad wrapper", `{"success":true,"GetContentOwnershipData":[]}`, false},
		{"ambiguous", `{"success":true,"items":[],"GetContentOwnershipData":{"success":false,"items":[{"asin":"id"}]}}`, false},
		{"duplicate key", `{"success":true,"success":true,"GetContentOwnershipData":{"success":false,"items":[{"asin":"id"}]}}`, false},
		{"bad items", `{"success":true,"GetContentOwnershipData":{"success":false,"items":{}}}`, false},
		{"bad id", `{"success":true,"GetContentOwnershipData":{"success":false,"items":[{"asin":"id\n"}]}}`, false},
		{"duplicate id", `{"success":true,"GetContentOwnershipData":{"success":false,"items":[{"asin":"id"},{"asin":"id"}]}}`, false},
		{"bad title", `{"success":true,"GetContentOwnershipData":{"success":false,"items":[{"asin":"id","title":null}]}}`, false},
		{"root error", `{"success":true,"error":{"code":"x"},"GetContentOwnershipData":{"success":false,"items":[{"asin":"id"}]}}`, false},
		{"wrapper error", `{"success":true,"GetContentOwnershipData":{"success":false,"error":null,"items":[{"asin":"id"}]}}`, false},
		{"wrapper status", `{"success":true,"GetContentOwnershipData":{"success":false,"status":false,"items":[{"asin":"id"}]}}`, false},
		{"wrapper status code", `{"success":true,"GetContentOwnershipData":{"success":false,"statusCode":500,"items":[{"asin":"id"}]}}`, false},
		{"root status code", `{"success":true,"statusCode":500,"GetContentOwnershipData":{"success":false,"items":[{"asin":"id"}]}}`, false},
		{"unknown success flag", `{"success":true,"GetContentOwnershipData":{"success":false,"Success":false,"items":[{"asin":"id"}]}}`, false},
		{"limit", `{"success":true,"GetContentOwnershipData":{"success":false,"items":[` + strings.Repeat(`{"asin":"x"},`, 1000) + `{"asin":"y"}]}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			books, err := parseLibrary([]byte(tc.input))
			if (err == nil) != tc.valid || tc.valid && len(books) != 1 {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}

func TestLibraryPatchedFlowSynthetic(t *testing.T) {
	calls := 0
	c, err := NewLibrary(&registration.Credentials{RefreshToken: "synthetic", Marketplace: registration.MarketplaceDE}, doerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case 1:
			return response(200, `{"response":{"tokens":{"cookies":{".amazon.de":[{"Name":"session-id","Value":"synthetic"}]}}}}`), nil
		case 2:
			return response(200, `<script>x={csrfToken:"wrong-token"}; var csrfToken="right-token"; y={csrfToken:"other-token"};</script>`), nil
		case 3:
			b, _ := io.ReadAll(r.Body)
			values, e := url.ParseQuery(string(b))
			if e != nil || values.Get("csrfToken") != "right-token" {
				t.Fatal("incorrect static token")
			}
			return response(200, `{"success":true,"GetContentOwnershipData":{"success":false,"items":[{"asin":"id","title":"title"}]}}`), nil
		default:
			t.Fatal("unexpected request")
			return nil, nil
		}
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := c.ReadLibrary(context.Background())
	if err != nil || calls != 3 || len(result.Books) != 1 || result.Source != "amazon_website" || !result.Experimental || result.Complete {
		t.Fatal("unexpected synthetic flow result")
	}
}

func TestLibraryDiagnosticStages(t *testing.T) {
	const cookies = `{"response":{"tokens":{"cookies":{".amazon.com":[{"Name":"x","Value":"secret-marker"}]}}}}`
	for _, tc := range []struct {
		name   string
		bodies []string
		status int
		stage  LibraryStage
		code   LibraryCode
	}{
		{"exchange", []string{"secret-marker"}, 500, LibraryStageCookieExchange, LibraryUnavailable},
		{"cookies", []string{"secret-marker {"}, 200, LibraryStageCookieSchema, LibraryUnsupportedResponse},
		{"csrf", []string{cookies, "<html>secret-marker</html>", "<html>", "<html>"}, 200, LibraryStageCSRFPage, LibraryUnsupportedResponse},
		{"catalog request", []string{cookies, `csrfToken="valid-token"`, "secret-marker"}, 500, LibraryStageCatalogRequest, LibraryUnavailable},
		{"catalog schema", []string{cookies, `csrfToken="valid-token"`, "secret-marker {"}, 200, LibraryStageCatalogSchema, LibraryUnsupportedResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := 0
			c, _ := NewLibrary(&registration.Credentials{RefreshToken: "secret-marker"}, doerFunc(func(*http.Request) (*http.Response, error) {
				body := tc.bodies[i]
				i++
				status := 200
				if i == len(tc.bodies) {
					status = tc.status
				}
				return response(status, body), nil
			}), nil)
			_, err := c.ReadLibrary(context.Background())
			e, ok := err.(*LibraryError)
			if !ok || e.Code != tc.code || e.DiagnosticStage != tc.stage {
				t.Fatalf("unexpected error: %v", err)
			}
			wantReason := LibraryReason("")
			if tc.stage == LibraryStageCatalogSchema {
				wantReason = LibraryReasonInvalidJSONObject
			}
			if e.DiagnosticReason != wantReason {
				t.Fatal("wrong diagnostic reason")
			}
			for _, v := range []any{e, *e} {
				b, _ := json.Marshal(v)
				for _, s := range []string{fmt.Sprintf("%v", v), fmt.Sprintf("%+v", v), fmt.Sprintf("%#v", v), string(b)} {
					if strings.Contains(s, "secret-marker") {
						t.Fatal("secret leak")
					}
				}
			}
		})
	}
	e := LibraryError{Code: LibraryUnsupportedResponse, DiagnosticStage: "secret-marker"}
	for _, v := range []any{e, &e} {
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), "secret-marker") || strings.Contains(fmt.Sprintf("%#v", v), "secret-marker") {
			t.Fatal("unknown stage leak")
		}
	}
}

func TestLibraryFlow(t *testing.T) {
	for _, tc := range []struct {
		market registration.Marketplace
		suffix string
	}{{registration.MarketplaceUS, "com"}, {registration.MarketplaceDE, "de"}} {
		t.Run(tc.suffix, func(t *testing.T) {
			calls := 0
			action := 0
			d := doerFunc(func(r *http.Request) (*http.Response, error) {
				step := calls % 4
				calls++
				if r.URL.Host != "www.amazon."+tc.suffix || r.URL.Scheme != "https" {
					t.Fatal("host")
				}
				b, _ := io.ReadAll(r.Body)
				if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > 30*time.Second {
					t.Fatal("deadline")
				}
				switch step {
				case 0:
					action++
					if r.Method != "POST" || r.URL.Path != "/ap/exchangetoken/cookies" || r.Header.Get("Cookie") != "" {
						t.Fatal("exchange")
					}
					form, e := url.ParseQuery(string(b))
					if e != nil || form.Get("source_token") != "refresh+marker" || form.Get("domain") != ".amazon."+tc.suffix || form.Get("app_version") != "4.60" || form.Get("app_name") != "Audible" || form.Get("requested_token_type") != "auth_cookies" || form.Get("source_token_type") != "refresh_token" || len(form) != 6 {
						t.Fatal("exchange form")
					}
					return response(200, fmt.Sprintf(`{"response":{"tokens":{"cookies":{".amazon.%s":[{"Name":"session-id","Value":"session%d"}]}}}}`, tc.suffix, action)), nil
				case 1, 2:
					path := libraryPdocs
					if step == 2 {
						path = "/hz/mycd/digital-console/contentlist/booksAll/dateDsc/"
					}
					if r.URL.Path != path || r.Header.Get("x-amzn-sessionid") != fmt.Sprintf("session%d", action) || r.Header.Get("Referer") != "https://read.amazon."+tc.suffix+"/" || r.Header.Get("User-Agent") != libraryUA {
						t.Fatal("html request")
					}
					if step == 1 {
						return response(200, "no csrf"), nil
					}
					return response(200, `csrfToken = "abc&+xyz"`), nil
				default:
					if r.URL.Path != "/hz/mycd/digital-console/ajax" || r.Method != "POST" || r.Header.Get("Referer") != "https://www.amazon."+tc.suffix+libraryPdocs {
						t.Fatal("ajax request")
					}
					values, e := url.ParseQuery(string(b))
					if e != nil || len(values) != 3 || values.Get("csrfToken") != "abc&+xyz" || values.Get("activity") != "GetContentOwnershipData" {
						t.Fatal("ajax form")
					}
					var actual, expected any
					if json.Unmarshal([]byte(values.Get("activityInput")), &actual) != nil || json.Unmarshal([]byte(libraryInput), &expected) != nil || fmt.Sprint(actual) != fmt.Sprint(expected) {
						t.Fatal("input")
					}
					return response(200, `{"success":true,"items":[{"asin":"long identifier-α","title":"Title Ω","authors":123}]}`), nil
				}
			})
			c, e := NewLibrary(&registration.Credentials{RefreshToken: "refresh+marker", Marketplace: tc.market}, d, func() time.Time { return time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC) })
			if e != nil {
				t.Fatal(e)
			}
			for i := 0; i < 2; i++ {
				v, e := c.ReadLibrary(context.Background())
				if e != nil || len(v.Books) != 1 || v.Books[0].ASIN != "long identifier-α" || v.Books[0].Title != "Title Ω" || v.Complete || !v.Experimental || v.Source != "amazon_website" || v.ObservedAt != "2025-01-02T03:04:05Z" {
					t.Fatalf("result=%+v err=%v", v, e)
				}
			}
			if calls != 8 {
				t.Fatal(calls)
			}
		})
	}
}
func TestLibrarySchema(t *testing.T) {
	tests := []struct {
		input string
		valid bool
	}{
		{`{"items":[]}`, true}, {`{"GetContentOwnershipData":{"items":[{"asin":"id"}]}}`, true},
		{`{}`, false}, {`{"success":false,"items":[]}`, false}, {`{"success":"true","items":[]}`, false}, {`{"items":[],"GetContentOwnershipData":{"items":[]}}`, false},
		{`{"items":null}`, false}, {`{"items":[{"asin":"x"},{"asin":"x"}]}`, false}, {`{"items":[{"asin":"x","title":3}]}`, false},
		{`{"items":[],"nested":{"x":1,"\u0078":2}}`, false}, {strings.Repeat("[", 34) + "0" + strings.Repeat("]", 34), false},
		{`{"items":[{"asin":"x","title":"` + strings.Repeat("a", 513) + `"}]}`, false},
		{`{"items":[` + strings.Repeat(`{"asin":"x"},`, 1000) + `{"asin":"y"}]}`, false},
	}
	for _, tc := range tests {
		v, e := parseLibrary([]byte(tc.input))
		if (e == nil) != tc.valid {
			t.Fatalf("valid=%v err=%v", tc.valid, e)
		}
		if tc.valid && v == nil {
			t.Fatal("nil books")
		}
	}
}
func TestLibraryCatalogReasons(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		reason      LibraryReason
	}{
		{"malformed", `{secret-marker`, LibraryReasonInvalidJSONObject},
		{"utf8", string([]byte{0xff}), LibraryReasonInvalidJSONObject},
		{"nonobject", `[]`, LibraryReasonInvalidJSONObject},
		{"null root", `null`, LibraryReasonInvalidJSONObject},
		{"duplicate key", `{"items":[],"items":[]}`, LibraryReasonInvalidJSONObject},
		{"trailing", `{"items":[]} {}`, LibraryReasonInvalidJSONObject},
		{"depth", strings.Repeat("[", 34) + "0" + strings.Repeat("]", 34), LibraryReasonInvalidJSONObject},
		{"false", `{"success":false,"items":[]}`, LibraryReasonSuccessFalse},
		{"success type", `{"success":"secret-marker","items":[]}`, LibraryReasonInvalidSuccess},
		{"nested false", `{"GetContentOwnershipData":{"success":false,"items":[]}}`, LibraryReasonSuccessFalse},
		{"nested success type", `{"GetContentOwnershipData":{"success":null,"items":[]}}`, LibraryReasonInvalidSuccess},
		{"missing", `{}`, LibraryReasonMissingItems},
		{"nested missing", `{"GetContentOwnershipData":{}}`, LibraryReasonMissingItems},
		{"ambiguous", `{"items":[],"GetContentOwnershipData":{"items":[]}}`, LibraryReasonAmbiguousItems},
		{"wrapper", `{"items":[],"GetContentOwnershipData":null}`, LibraryReasonInvalidWrapper},
		{"nonarray", `{"items":null}`, LibraryReasonInvalidItems},
		{"nested nonarray", `{"GetContentOwnershipData":{"items":{}}}`, LibraryReasonInvalidItems},
		{"limit", `{"items":[` + strings.Repeat(`{"asin":"x"},`, 1000) + `{"asin":"y"}]}`, LibraryReasonItemsLimit},
		{"item", `{"items":[null]}`, LibraryReasonInvalidItem},
		{"missing id", `{"items":[{}]}`, LibraryReasonInvalidASIN},
		{"id type", `{"items":[{"asin":1}]}`, LibraryReasonInvalidASIN},
		{"empty id", `{"items":[{"asin":""}]}`, LibraryReasonInvalidASIN},
		{"unsafe id", `{"items":[{"asin":"secret-marker\n"}]}`, LibraryReasonInvalidASIN},
		{"long id", `{"items":[{"asin":"` + strings.Repeat("a", 1025) + `"}]}`, LibraryReasonInvalidASIN},
		{"duplicate id", `{"items":[{"asin":"secret-marker"},{"asin":"secret-marker"}]}`, LibraryReasonDuplicateASIN},
		{"title type", `{"items":[{"asin":"x","title":null}]}`, LibraryReasonInvalidTitle},
		{"unsafe title", `{"items":[{"asin":"x","title":"secret-marker\n"}]}`, LibraryReasonInvalidTitle},
		{"long title", `{"items":[{"asin":"x","title":"` + strings.Repeat("a", 513) + `"}]}`, LibraryReasonInvalidTitle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			books, err := parseLibrary([]byte(tc.input))
			e, ok := err.(*LibraryError)
			if books != nil || !ok || e.Code != LibraryUnsupportedResponse || e.DiagnosticStage != LibraryStageCatalogSchema || e.CatalogReason() != tc.reason {
				t.Fatal("wrong catalog rejection")
			}
			for _, v := range []any{e, *e} {
				b, err := json.Marshal(v)
				var body map[string]string
				if err != nil || json.Unmarshal(b, &body) != nil || len(body) != 3 || body["diagnostic_reason"] != string(tc.reason) || strings.Contains(string(b), "secret-marker") {
					t.Fatal("unsafe catalog serialization")
				}
				for _, format := range []string{"%v", "%+v", "%#v"} {
					if fmt.Sprintf(format, v) != string(LibraryUnsupportedResponse) {
						t.Fatal("unsafe formatting")
					}
				}
			}
		})
	}
	for _, input := range []string{`{"items":[]}`, `{"GetContentOwnershipData":{"success":true,"items":[]}}`, `{"success":true,"items":[{"asin":"full-identifier-α","title":"Safe Ω"}]}`, `{"GetContentOwnershipData":{"items":[{"asin":"id"}]}}`} {
		books, err := parseLibrary([]byte(input))
		if err != nil || books == nil {
			t.Fatal("recognized catalog changed")
		}
		if len(books) > 0 && books[0].ASIN == "id" && books[0].Title != "Untitled document" {
			t.Fatal("default title changed")
		}
	}
}

func TestLibraryReasonSerializationGate(t *testing.T) {
	for _, e := range []LibraryError{
		{Code: LibraryUnsupportedResponse, DiagnosticStage: LibraryStageCatalogSchema, DiagnosticReason: "secret-marker"},
		{Code: LibraryUnsupportedResponse, DiagnosticStage: "secret-marker", DiagnosticReason: LibraryReasonMissingItems},
		{Code: LibraryUnsupportedResponse, DiagnosticStage: LibraryStageCookieSchema, DiagnosticReason: LibraryReasonMissingItems},
		{Code: LibraryInvalidCredentials, DiagnosticStage: LibraryStageCatalogSchema, DiagnosticReason: LibraryReasonMissingItems},
		{Code: LibraryMissingRefreshToken, DiagnosticStage: LibraryStageCatalogSchema, DiagnosticReason: LibraryReasonMissingItems},
		{Code: LibraryUnauthorized, DiagnosticStage: LibraryStageCatalogSchema, DiagnosticReason: LibraryReasonMissingItems},
		{Code: "unknown", DiagnosticStage: LibraryStageCatalogSchema, DiagnosticReason: LibraryReasonMissingItems},
	} {
		for _, v := range []any{e, &e} {
			b, err := json.Marshal(v)
			if err != nil || strings.Contains(string(b), "diagnostic_reason") || strings.Contains(string(b), "secret-marker") {
				t.Fatal("reason gate failed")
			}
			for _, f := range []string{"%v", "%+v", "%#v"} {
				if fmt.Sprintf(f, v) != string(e.Code) {
					t.Fatal("reason leaked in formatting")
				}
			}
		}
		if e.Error() != string(e.Code) {
			t.Fatal("public error changed")
		}
	}
}

func TestLibraryErrorsAndRedaction(t *testing.T) {
	if _, e := NewLibrary(&registration.Credentials{}, nil, nil); e.Error() != string(LibraryMissingRefreshToken) {
		t.Fatal(e)
	}
	if _, e := NewLibrary(&registration.Credentials{RefreshToken: "marker", Marketplace: "other"}, nil, nil); e.Error() != string(LibraryInvalidCredentials) {
		t.Fatal(e)
	}
	for status, code := range map[int]LibraryCode{301: LibraryRedirectRejected, 401: LibraryUnauthorized, 403: LibraryForbidden, 429: LibraryRateLimited, 500: LibraryUnavailable} {
		c, _ := NewLibrary(&registration.Credentials{RefreshToken: "secret-marker"}, doerFunc(func(*http.Request) (*http.Response, error) { return response(status, "secret-marker"), nil }), nil)
		_, e := c.ReadLibrary(context.Background())
		if e == nil || e.Error() != string(code) {
			t.Fatal(status, e)
		}
	}
	c, _ := NewLibrary(&registration.Credentials{RefreshToken: "secret-marker"}, doerFunc(func(*http.Request) (*http.Response, error) { return response(200, "Robot Check"), nil }), nil)
	_, e := c.ReadLibrary(context.Background())
	if e.Error() != string(LibraryChallenge) {
		t.Fatal(e)
	}
	for _, v := range []any{c, *c} {
		for _, f := range []string{"%v", "%+v", "%#v"} {
			if got := fmt.Sprintf(f, v); got != "nativekindle.LibraryClient" {
				t.Fatal("format leak")
			}
		}
	}
	c, _ = NewLibrary(&registration.Credentials{RefreshToken: "secret-marker"}, doerFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, fmt.Errorf("secret-marker")
	}), nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, e = c.ReadLibrary(ctx)
	if e.Error() != string(LibraryUnavailable) {
		t.Fatal(e)
	}
}
func TestLibraryCookieSafety(t *testing.T) {
	for _, body := range []string{`{"response":{"tokens":{"cookies":{".evil.com":[{"Name":"x","Value":"secret"}]}}}}`, `{"response":{"tokens":{"cookies":{".amazon.com":[{"Name":"x","Value":"a"},{"Name":"x","Value":"b"}]}}}}`, `{"response":{"tokens":{"cookies":{".amazon.com":[{"Name":"x","Value":"a\"b"}]}}}}`} {
		if e := exchangeCookies([]byte(body), "com", websiteCookies{}); e == nil {
			t.Fatal("unsafe cookie accepted")
		}
	}
	s := websiteCookies{}
	if e := exchangeCookies([]byte(`{"response":{"tokens":{"cookies":{".amazon.com":[{"Name":"x","Value":"\"safe\""}]}}}}`), "com", s); e != nil || s["x"].Value != "safe" {
		t.Fatal("quoted cookie")
	}
	resp := response(200, "")
	resp.Header.Add("Set-Cookie", "x=secret; Domain=evil.com; Path=/")
	if e := s.absorb(resp, "com", "/"); e == nil {
		t.Fatal("foreign set-cookie")
	}
}

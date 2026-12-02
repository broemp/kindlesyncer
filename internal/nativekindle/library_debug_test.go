package nativekindle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"kindlesyncer/internal/registration"
)

var debugNow = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func debugCreds() *registration.Credentials {
	return &registration.Credentials{RefreshToken: "REFRESH-MARKER", AccessToken: "ACCESS-MARKER", ADPToken: "ADP-MARKER", DevicePrivateKey: "PRIVATE-KEY-MARKER\nprivate material", DeviceSerial: "SERIAL-MARKER"}
}

const debugCookies = `{"response":{"tokens":{"cookies":{".amazon.com":[{"Name":"session-id","Value":"COOKIE-MARKER"},{"Name":"at-main","Value":"AUTH-COOKIE-MARKER"},{"Name":"UNKNOWN-COOKIE-NAME-MARKER","Value":"UNKNOWN-COOKIE-MARKER"}]}},"ACCESS-MARKER":"PRIVATE-KEY-MARKER"},"UNKNOWN-JSON-KEY-MARKER":"REFRESH-MARKER"}`
const debugHTML = `<html><!-- EMAIL-MARKER@example.test https://URL-MARKER.invalid/ UUID-MARKER CODE-MARKER --><script>csrfToken="CSRF-MARKER"</script></html>`
const debugCatalog = `{"success":false,"error":{"code":"InvalidRequestException","message":"The clientId parameter is required","UNKNOWN-ERROR-KEY-MARKER":"ACCESS-MARKER"},"items":[{"asin":"ASIN-MARKER","title":"TITLE-MARKER"}],"UNKNOWN-JSON-KEY-MARKER":"REFRESH-MARKER"}`

func debugOptions(b *bytes.Buffer, until time.Time) LibraryDebugOptions {
	return LibraryDebugOptions{Until: until, Printf: log.New(b, "", 0).Printf}
}

func debugRecords(t *testing.T, b *bytes.Buffer) []map[string]any {
	t.Helper()
	var records []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(b.Bytes()), []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		if len(line) > libraryDebugRecordLimit {
			t.Fatal("oversized record")
		}
		var r map[string]any
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatal("not a single-line JSON record")
		}
		records = append(records, r)
	}
	return records
}

func noDebugSecrets(t *testing.T, b []byte) {
	t.Helper()
	for _, marker := range []string{"REFRESH-MARKER", "ACCESS-MARKER", "ADP-MARKER", "PRIVATE-KEY-MARKER", "SERIAL-MARKER", "COOKIE-MARKER", "CSRF-MARKER", "ASIN-MARKER", "TITLE-MARKER", "EMAIL-MARKER", "URL-MARKER", "UUID-MARKER", "CODE-MARKER", "UNKNOWN-COOKIE-NAME-MARKER", "UNKNOWN-JSON-KEY-MARKER", "UNKNOWN-ERROR-KEY-MARKER", "LOCATION-MARKER", "HEADER-MARKER", "ERROR-MARKER"} {
		if bytes.Contains(b, []byte(marker)) {
			t.Fatalf("debug leaked synthetic marker %s", marker)
		}
	}
}

func TestLibraryDebugPerHopSafeAndUseful(t *testing.T) {
	for _, catalog := range []string{debugCatalog, `{"GetContentOwnershipData":` + debugCatalog + `}`} {
		var logs bytes.Buffer
		calls := 0
		c, err := NewLibrary(debugCreds(), doerFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			requestBody, _ := io.ReadAll(r.Body)
			var body, media string
			switch r.URL.Path {
			case "/ap/exchangetoken/cookies":
				body, media = debugCookies, "application/json; secret=HEADER-MARKER"
				if !bytes.Contains(requestBody, []byte("REFRESH-MARKER")) {
					t.Fatal("trace altered real request")
				}
			case libraryPdocs:
				body, media = debugHTML, "text/html"
				if r.Header.Get("x-amzn-sessionid") != "COOKIE-MARKER" {
					t.Fatal("session header altered")
				}
			case "/hz/mycd/digital-console/ajax":
				body, media = catalog, "application/json"
				if !bytes.Contains(requestBody, []byte("CSRF-MARKER")) {
					t.Fatal("csrf altered")
				}
			default:
				t.Fatal("additional request")
			}
			resp := response(200, body)
			resp.Header.Set("Content-Type", media)
			resp.Header.Set("Authorization", "HEADER-MARKER")
			resp.Header.Set("Set-Cookie", "rotated=ROTATED-COOKIE-MARKER; Path=/")
			return resp, nil
		}), func() time.Time { return debugNow }, debugOptions(&logs, debugNow.Add(time.Minute)))
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			_, err = c.ReadLibrary(context.Background())
			e, ok := err.(*LibraryError)
			if !ok || e.CatalogReason() != LibraryReasonSuccessFalse {
				t.Fatal("business rejection changed")
			}
		}
		if calls != 6 {
			t.Fatal("trace added requests or retried")
		}
		records := debugRecords(t, &logs)
		if len(records) != 12 {
			t.Fatal("missing request/response pairs", len(records))
		}
		idPattern := regexp.MustCompile(`^[0-9a-f]{32}$`)
		for i, r := range records {
			if r["event"] != "amazon_library_trace" || r["marketplace"] != "us" || !idPattern.MatchString(r["action"].(string)) || r["action"] != records[i/6*6]["action"] {
				t.Fatal("bad per-action correlation")
			}
			if r["elapsed_ms"].(float64) < 0 || r["elapsed_ms"].(float64) > 30000 {
				t.Fatal("unbounded elapsed time")
			}
			if i%2 == 0 && r["direction"] != "request" || i%2 == 1 && r["direction"] != "response" {
				t.Fatal("unpaired directions")
			}
		}
		if records[0]["action"] == records[6]["action"] {
			t.Fatal("correlation reused between actions")
		}
		exchange := records[0]["body"].(map[string]any)
		if exchange["source_token"] != "[REDACTED]" || exchange["app_name"] != "Audible" || len(exchange) != 6 {
			t.Fatal("exchange body not a static safe view")
		}
		request := records[4]["body"].(map[string]any)
		if request["csrfToken"] != "[REDACTED]" || request["activity"] != "GetContentOwnershipData" || len(request) != 3 || request["activityInput"].(map[string]any)["contentType"] != "KindlePDoc" {
			t.Fatal("catalog body not a static safe view")
		}
		presence := records[4]["known_cookie_presence"].(map[string]any)
		if len(presence) != 3 || presence["session-id"] != true || presence["at-main"] != true || presence["at-main-de"] != false {
			t.Fatal("known cookie presence missing")
		}
		html := records[3]["body"].(map[string]any)
		if len(html) != 3 || html["csrf_pattern_present"] != true || html["utf8"] != true || html["challenge_present"] != false {
			t.Fatal("HTML summary changed")
		}
		last := records[5]
		if last["diagnostic_stage"] != "catalog_schema" || last["diagnostic_reason"] != "success_false" || last["parse_outcome"] != "rejected" || last["status"] != float64(200) || last["media_type"] != "application/json" {
			t.Fatal("missing catalog outcome")
		}
		view := last["body"].(map[string]any)
		if nested, ok := view["GetContentOwnershipData"]; ok {
			view = nested.(map[string]any)
		}
		if view["success"] != "false" || view["items"] != "array_redacted" {
			t.Fatal("success location/items summary missing")
		}
		failure := view["error"].(map[string]any)
		if failure["code"].(map[string]any)["category"] != "invalid_request" {
			t.Fatal("safe known category missing")
		}
		flags := failure["message"].(map[string]any)["lexical_flags"].([]any)
		if fmt.Sprint(flags) != "[mentions_client_id mentions_required]" {
			t.Fatal("safe lexical detail missing")
		}
		noDebugSecrets(t, logs.Bytes())
		for _, value := range []any{c, *c} {
			encoded, _ := json.Marshal(value)
			noDebugSecrets(t, encoded)
			for _, format := range []string{"%v", "%+v", "%#v"} {
				if fmt.Sprintf(format, value) != "nativekindle.LibraryClient" {
					t.Fatal("client fallback exposed trace secrets")
				}
			}
		}
	}
}

func TestLibraryDebugFallbackPathsAndMarketplace(t *testing.T) {
	var logs bytes.Buffer
	calls := 0
	creds := debugCreds()
	creds.Marketplace = registration.MarketplaceDE
	c, _ := NewLibrary(creds, doerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "www.amazon.de" {
			t.Fatal("marketplace changed")
		}
		switch r.URL.Path {
		case "/ap/exchangetoken/cookies":
			return response(200, strings.ReplaceAll(strings.ReplaceAll(debugCookies, ".amazon.com", ".amazon.de"), "at-main", "at-main-de")), nil
		case libraryPdocs, "/hz/mycd/digital-console/contentlist/booksAll/dateDsc/":
			return response(200, "<html>EMAIL-MARKER@example.test</html>"), nil
		case "/hz/mycd/myx":
			return response(200, debugHTML), nil
		default:
			return response(200, `{"items":[]}`), nil
		}
	}), func() time.Time { return debugNow }, debugOptions(&logs, debugNow.Add(time.Minute)))
	result, err := c.ReadLibrary(context.Background())
	if err != nil || result == nil || result.Complete || calls != 5 {
		t.Fatal("fallback behavior changed")
	}
	records := debugRecords(t, &logs)
	if len(records) != 10 {
		t.Fatal("missing fallback request pairs")
	}
	for i, endpoint := range []string{"cookie_exchange", "pdocs_page", "books_page", "mycd_page", "catalog"} {
		if records[2*i]["endpoint"] != endpoint || records[2*i+1]["endpoint"] != endpoint || records[2*i]["marketplace"] != "de" {
			t.Fatal("bad fixed endpoint")
		}
	}
	if records[3]["parse_outcome"] != "csrf_missing" || records[5]["parse_outcome"] != "csrf_missing" || records[7]["parse_outcome"] != "csrf_found" {
		t.Fatal("CSRF fallback outcome missing")
	}
	if records[8]["known_cookie_presence"].(map[string]any)["at-main-de"] != true {
		t.Fatal("DE known cookie missing")
	}
	noDebugSecrets(t, logs.Bytes())
}

func TestLibraryDebugSecretLiteralVetoInFlow(t *testing.T) {
	for _, secret := range []string{"REFRESH-MARKER", "ACCESS-MARKER", "ADP-MARKER", "PRIVATE-KEY-MARKER\nprivate material", "SERIAL-MARKER", "COOKIE-MARKER", "AUTH-COOKIE-MARKER", "CSRF-MARKER", "ROTATED-COOKIE-MARKER"} {
		var logs bytes.Buffer
		body, _ := json.Marshal(map[string]any{"success": false, "error": map[string]any{"message": "invalid token " + secret}})
		c, _ := NewLibrary(debugCreds(), doerFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/ap/exchangetoken/cookies":
				return response(200, debugCookies), nil
			case libraryPdocs:
				resp := response(200, debugHTML)
				resp.Header.Set("Set-Cookie", "rotated=ROTATED-COOKIE-MARKER; Path=/")
				return resp, nil
			default:
				return response(200, string(body)), nil
			}
		}), func() time.Time { return debugNow }, debugOptions(&logs, debugNow.Add(time.Minute)))
		if _, err := c.ReadLibrary(context.Background()); err == nil {
			t.Fatal("false response accepted")
		}
		records := debugRecords(t, &logs)
		field := records[5]["body"].(map[string]any)["error"].(map[string]any)["message"].(map[string]any)
		if len(field) != 1 {
			t.Fatal("secret literal failed to veto lexical extraction in actual flow")
		}
		noDebugSecrets(t, logs.Bytes())
	}
}

func TestLibraryDebugErrorExtractionIsClosed(t *testing.T) {
	trace := &libraryTrace{clock: func() time.Time { return debugNow }, options: LibraryDebugOptions{Until: debugNow.Add(time.Minute)}}
	for _, secret := range []string{"REFRESH-MARKER", "COOKIE-MARKER", "CSRF-MARKER", "Invalid request", "required"} {
		trace.addSecret(secret)
		field := trace.errorField("invalid token " + secret)
		if len(field) != 1 {
			t.Fatal("secret literal failed to veto lexical/category extraction")
		}
	}
	trace.secrets = nil
	for _, value := range []any{"REFRESH-MARKER\nERROR-MARKER", "https://URL-MARKER.invalid/?csrf=UUID-MARKER", "EMAIL-MARKER@example.test", "123456789012345678901234567890", strings.Repeat("invalid ", 40), "invalidated clientIds atoken session2", map[string]any{"UNKNOWN-ERROR-KEY-MARKER": "ACCESS-MARKER"}, []any{"TITLE-MARKER"}, json.Number("12345"), true, nil} {
		field := trace.errorField(value)
		b, err := json.Marshal(field)
		if err != nil {
			t.Fatal(err)
		}
		noDebugSecrets(t, b)
		if _, ok := field["category"]; ok {
			t.Fatal("unknown string got category")
		}
	}
	if field := trace.errorField("invalidated clientIds atoken session2"); len(field) != 1 {
		t.Fatal("vocabulary matched inside identifiers")
	}
	if field := trace.errorField("clientId is missing and required"); fmt.Sprint(field["lexical_flags"]) != "[mentions_client_id mentions_missing mentions_required]" {
		t.Fatal("new error text lost fixed lexical flags")
	}
	trace.unsafe = true
	if len(trace.errorField("invalid token")) != 1 {
		t.Fatal("incomplete secret screening not fail-closed")
	}
	trace.secrets = []string{"REFRESH-MARKER"}
	for _, v := range []any{trace, *trace} {
		b, _ := json.Marshal(v)
		if string(b) != `{}` || fmt.Sprintf("%#v", v) != "[library trace]" || fmt.Sprintf("%+v", v) != "[library trace]" {
			t.Fatal("trace formatting exposed state")
		}
	}
}

func TestLibraryDebugDefaultOffExpiryAndBrokenSink(t *testing.T) {
	for _, mode := range []string{"default", "expired", "inflight", "panic", "nil sink"} {
		t.Run(mode, func(t *testing.T) {
			now := debugNow
			var logs bytes.Buffer
			opts := debugOptions(&logs, now.Add(time.Second))
			switch mode {
			case "default":
				opts = LibraryDebugOptions{}
			case "expired":
				opts.Until = now
			case "panic":
				opts.Printf = func(string, ...any) { panic("ERROR-MARKER") }
			case "nil sink":
				opts.Printf = nil
			}
			calls := 0
			c, _ := NewLibrary(debugCreds(), doerFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if mode == "inflight" {
					now = opts.Until // Even the already-started exchange response is suppressed.
				}
				switch r.URL.Path {
				case "/ap/exchangetoken/cookies":
					return response(200, debugCookies), nil
				case libraryPdocs:
					return response(200, debugHTML), nil
				default:
					return response(200, `{"items":[]}`), nil
				}
			}), func() time.Time { return now }, opts)
			result, err := c.ReadLibrary(context.Background())
			if err != nil || result == nil || result.Complete || calls != 3 {
				t.Fatal("debug altered success/business flow")
			}
			want := 0
			if mode == "inflight" {
				want = 1
			}
			if len(debugRecords(t, &logs)) != want {
				t.Fatal("default-off or in-flight expiry failed")
			}
		})
	}
	now := debugNow
	var logs bytes.Buffer
	trace := &libraryTrace{clock: func() time.Time { return now }, options: debugOptions(&logs, now.Add(time.Second))}
	hop := trace.begin("POST", "/hz/mycd/digital-console/ajax", 1, nil)
	trace.capture(hop, response(200, ""), []byte(`{"success":false}`), true, 4<<20, nil)
	now = trace.options.Until
	trace.finish(LibraryStageCatalogSchema, libraryCatalogError(LibraryReasonSuccessFalse), "")
	now = debugNow
	trace.finish(LibraryStageCatalogSchema, nil, "accepted")
	if len(debugRecords(t, &logs)) != 1 {
		t.Fatal("expiry between capture and emission or clock rollback failed")
	}
}

func TestLibraryDebugBoundsAndFailures(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		status int
		body   string
	}{
		{"duplicate", 200, `{"success":false,"success":true,"UNKNOWN-JSON-KEY-MARKER":"ACCESS-MARKER"}`},
		{"malformed", 200, `{"error":"REFRESH-MARKER`},
		{"nonobject", 200, `["TITLE-MARKER"]`},
		{"depth", 200, strings.Repeat("[", 34) + "0" + strings.Repeat("]", 34)},
		{"oversized", 200, strings.Repeat("TITLE-MARKER", (4<<20)/12+1)},
		{"redirect", 302, "LOCATION-MARKER"},
		{"challenge", 200, "captcha ERROR-MARKER"},
		{"transport", 0, "ERROR-MARKER"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var outcomes []string
			for _, enabled := range []bool{false, true} {
				var logs bytes.Buffer
				calls := 0
				opts := LibraryDebugOptions{}
				if enabled {
					opts = debugOptions(&logs, debugNow.Add(time.Minute))
				}
				c, _ := NewLibrary(debugCreds(), doerFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					if calls == 1 {
						return response(200, debugCookies), nil
					}
					if calls == 2 {
						return response(200, debugHTML), nil
					}
					if scenario.status == 0 {
						return nil, errors.New(scenario.body)
					}
					resp := response(scenario.status, scenario.body)
					resp.Header.Set("Content-Type", "application/HEADER-MARKER; email=EMAIL-MARKER@example.test")
					resp.Header.Set("Location", "https://LOCATION-MARKER.invalid/REFRESH-MARKER")
					return resp, nil
				}), func() time.Time { return debugNow }, opts)
				result, err := c.ReadLibrary(context.Background())
				if result != nil || err == nil || calls != 3 {
					t.Fatal("business failure changed")
				}
				b, _ := json.Marshal(err)
				outcomes = append(outcomes, string(b))
				noDebugSecrets(t, logs.Bytes())
				if enabled {
					records := debugRecords(t, &logs)
					if len(records) != 6 {
						t.Fatal("missing failure trace")
					}
					last := records[5]
					if last["parse_outcome"] != "rejected" {
						t.Fatal("missing rejected outcome")
					}
					if scenario.name == "oversized" && (last["body_bytes"] != float64(4<<20) || last["body_bytes_capped"] != true) {
						t.Fatal("body cap changed")
					}
					if scenario.name == "redirect" && last["body_read"] != false {
						t.Fatal("trace read rejected response body")
					}
				}
			}
			if outcomes[0] != outcomes[1] {
				t.Fatal("debug changed public error")
			}
		})
	}
	var logs bytes.Buffer
	trace := &libraryTrace{clock: func() time.Time { return debugNow }, options: debugOptions(&logs, debugNow.Add(time.Minute))}
	r := libraryTraceRecord{Event: "amazon_library_trace", Direction: "response", Body: map[string]any{"structure": strings.Repeat("redacted", 2000)}}
	trace.emit(r)
	if logs.Len() != 0 {
		t.Fatal("oversized record emitted")
	}
	r.Body = map[string]any{"structure": "object"}
	for i := 0; i < 1000; i++ {
		trace.emit(r)
	}
	if logs.Len() == 0 || logs.Len() > libraryDebugActionLimit || trace.used > libraryDebugActionLimit {
		t.Fatal("action cap failed")
	}
	debugRecords(t, &logs)
}

func TestLibraryDebugConcurrentActions(t *testing.T) {
	var logs bytes.Buffer
	c, _ := NewLibrary(debugCreds(), doerFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/ap/exchangetoken/cookies":
			return response(200, debugCookies), nil
		case libraryPdocs:
			return response(200, debugHTML), nil
		default:
			return response(200, `{"items":[]}`), nil
		}
	}), func() time.Time { return debugNow }, debugOptions(&logs, debugNow.Add(time.Minute)))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.ReadLibrary(context.Background()); err != nil {
				t.Error("read changed")
			}
		}()
	}
	wg.Wait()
	records := debugRecords(t, &logs)
	ids := make(map[string]int)
	for _, r := range records {
		ids[r["action"].(string)]++
	}
	if len(ids) != 8 {
		t.Fatal("actions share identity")
	}
	for _, count := range ids {
		if count != 6 {
			t.Fatal("cross-action trace state")
		}
	}
	noDebugSecrets(t, logs.Bytes())
}

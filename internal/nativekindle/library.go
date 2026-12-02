package nativekindle

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"kindlesyncer/internal/registration"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
)

// LibraryCode is a closed set of sanitized website catalog outcomes.
type LibraryCode string

const (
	LibraryMissingRefreshToken LibraryCode = "missing_refresh_token"
	LibraryInvalidCredentials  LibraryCode = "invalid_credentials"
	LibraryUnauthorized        LibraryCode = "unauthorized"
	LibraryForbidden           LibraryCode = "forbidden"
	LibraryRateLimited         LibraryCode = "rate_limited"
	LibraryRedirectRejected    LibraryCode = "redirect_rejected"
	LibraryChallenge           LibraryCode = "challenge"
	LibraryUnsupportedResponse LibraryCode = "unsupported_response"
	LibraryUnavailable         LibraryCode = "unavailable"
)

type LibraryStage string

const (
	LibraryStageCookieExchange LibraryStage = "cookie_exchange"
	LibraryStageCookieSchema   LibraryStage = "cookie_schema"
	LibraryStageCSRFPage       LibraryStage = "csrf_page"
	LibraryStageCatalogRequest LibraryStage = "catalog_request"
	LibraryStageCatalogSchema  LibraryStage = "catalog_schema"
)

func (s LibraryStage) Valid() bool {
	switch s {
	case LibraryStageCookieExchange, LibraryStageCookieSchema, LibraryStageCSRFPage, LibraryStageCatalogRequest, LibraryStageCatalogSchema:
		return true
	}
	return false
}

// LibraryReason identifies an existing catalog rejection, never provider content.
// InvalidJSONObject includes malformed/duplicate-key JSON, invalid UTF-8,
// structural limits and non-object roots. Missing success flags remain accepted.
type LibraryReason string

const (
	LibraryReasonInvalidJSONObject LibraryReason = "invalid_json_object"
	LibraryReasonInvalidSuccess    LibraryReason = "invalid_success"
	LibraryReasonSuccessFalse      LibraryReason = "success_false"
	LibraryReasonMissingItems      LibraryReason = "missing_items"
	LibraryReasonAmbiguousItems    LibraryReason = "ambiguous_items"
	LibraryReasonInvalidWrapper    LibraryReason = "invalid_wrapper"
	LibraryReasonInvalidItems      LibraryReason = "invalid_items"
	LibraryReasonItemsLimit        LibraryReason = "items_limit"
	LibraryReasonInvalidItem       LibraryReason = "invalid_item"
	LibraryReasonInvalidASIN       LibraryReason = "invalid_asin"
	LibraryReasonDuplicateASIN     LibraryReason = "duplicate_asin"
	LibraryReasonInvalidTitle      LibraryReason = "invalid_title"
)

func (r LibraryReason) Valid() bool {
	switch r {
	case LibraryReasonInvalidJSONObject, LibraryReasonInvalidSuccess, LibraryReasonSuccessFalse, LibraryReasonMissingItems, LibraryReasonAmbiguousItems, LibraryReasonInvalidWrapper, LibraryReasonInvalidItems, LibraryReasonItemsLimit, LibraryReasonInvalidItem, LibraryReasonInvalidASIN, LibraryReasonDuplicateASIN, LibraryReasonInvalidTitle:
		return true
	}
	return false
}

type LibraryError struct {
	Code             LibraryCode   `json:"Code"`
	DiagnosticStage  LibraryStage  `json:"-"`
	DiagnosticReason LibraryReason `json:"-"`
}

// CatalogReason is the sole serialization gate for catalog-only diagnostics.
func (e LibraryError) CatalogReason() LibraryReason {
	if e.Code == LibraryUnsupportedResponse && e.DiagnosticStage == LibraryStageCatalogSchema && e.DiagnosticReason.Valid() {
		return e.DiagnosticReason
	}
	return ""
}

func (e LibraryError) String() string   { return string(e.Code) }
func (e LibraryError) GoString() string { return string(e.Code) }
func (e LibraryError) MarshalJSON() ([]byte, error) {
	stage := e.DiagnosticStage
	if !stage.Valid() {
		stage = ""
	}
	return json.Marshal(struct {
		Code   LibraryCode   `json:"Code"`
		Stage  LibraryStage  `json:"diagnostic_stage,omitempty"`
		Reason LibraryReason `json:"diagnostic_reason,omitempty"`
	}{e.Code, stage, e.CatalogReason()})
}
func (e *LibraryError) Error() string { return string(e.Code) }
func libraryStageError(err error, stage LibraryStage) error {
	code := LibraryUnavailable
	if e, ok := err.(*LibraryError); ok && e != nil {
		code = e.Code
	}
	result := &LibraryError{Code: code, DiagnosticStage: stage}
	if e, ok := err.(*LibraryError); ok && e != nil && stage == LibraryStageCatalogSchema {
		result.DiagnosticReason = e.CatalogReason()
	}
	return result
}
func libraryError(c LibraryCode) error { return &LibraryError{Code: c} }
func libraryCatalogError(reason LibraryReason) error {
	return &LibraryError{Code: LibraryUnsupportedResponse, DiagnosticStage: LibraryStageCatalogSchema, DiagnosticReason: reason}
}

type LibraryClient struct {
	refresh string
	suffix  string
	doer    Doer
	clock   func() time.Time
	debug   LibraryDebugOptions
	// Only present for temporary debug classification vetoes; never serialized.
	debugSecrets []string
}

func (LibraryClient) String() string               { return "nativekindle.LibraryClient" }
func (LibraryClient) GoString() string             { return "nativekindle.LibraryClient" }
func (LibraryClient) MarshalJSON() ([]byte, error) { return []byte(`{}`), nil }

type LibraryBook struct {
	ASIN  string `json:"asin"`
	Title string `json:"title"`
}
type LibraryResult struct {
	Source       string        `json:"source"`
	Experimental bool          `json:"experimental"`
	Complete     bool          `json:"complete"`
	Books        []LibraryBook `json:"books"`
	ObservedAt   string        `json:"observed_at"`
}

func NewLibrary(creds *registration.Credentials, doer Doer, clock func() time.Time, debug ...LibraryDebugOptions) (*LibraryClient, error) {
	if creds == nil {
		return nil, libraryError(LibraryInvalidCredentials)
	}
	if creds.RefreshToken == "" {
		return nil, libraryError(LibraryMissingRefreshToken)
	}
	if len(creds.RefreshToken) > 65536 || !utf8.ValidString(creds.RefreshToken) || strings.ContainsAny(creds.RefreshToken, "\r\n\x00") {
		return nil, libraryError(LibraryInvalidCredentials)
	}
	market, err := registration.ParseMarketplace(string(creds.Marketplace))
	if err != nil {
		return nil, libraryError(LibraryInvalidCredentials)
	}
	suffix := "com"
	if market == registration.MarketplaceDE {
		suffix = "de"
	}
	if doer == nil {
		doer = &http.Client{}
	}
	if hc, ok := doer.(*http.Client); ok {
		clone := *hc
		clone.Jar = nil
		clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		if clone.Timeout <= 0 || clone.Timeout > 30*time.Second {
			clone.Timeout = 30 * time.Second
		}
		doer = &clone
	}
	if clock == nil {
		clock = time.Now
	}
	c := &LibraryClient{refresh: creds.RefreshToken, suffix: suffix, doer: doer, clock: clock}
	if len(debug) == 1 && debug[0].Printf != nil && clock().Before(debug[0].Until) {
		c.debug = debug[0]
		c.debugSecrets = []string{creds.RefreshToken, creds.AccessToken, creds.ADPToken, creds.DevicePrivateKey, creds.DeviceSerial}
	}
	return c, nil
}

const libraryUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.6 Safari/605.1.15"
const libraryPdocs = "/hz/mycd/digital-console/contentlist/pdocsAll/dateDsc/"
const libraryInput = `{"contentType":"KindlePDoc","contentCategoryReference":"pdocs","itemStatusList":["Active"],"showSharedContent":true,"fetchCriteria":{"sortOrder":"DESCENDING","sortIndex":"DATE","startIndex":0,"batchSize":1000,"totalContentCount":-1},"surfaceType":"LargeDesktop"}`

// Retained for the existing debug classifier; selection uses the static AST.
var libraryCSRF = []*regexp.Regexp{regexp.MustCompile(`csrfToken["']?\s*[:=]\s*["']([^"']+)["']`), regexp.MustCompile(`name=["']csrfToken["']\s+value=["']([^"']+)["']`)}

// csrfParseBounds is a conservative raw-source budget, not a JavaScript lexer.
// It counts text inside comments and literals as well as executable syntax.
func csrfParseBounds(s string) bool {
	if len(s) > 32<<10 {
		return false
	}
	words, punctuation, opening := 0, 0, 0
	inWord := false
	for _, c := range s {
		word := unicode.IsLetter(c) || unicode.IsNumber(c) || unicode.IsMark(c) || c == '_' || c == '$'
		if word {
			if !inWord {
				words++
			}
		} else if !unicode.IsSpace(c) {
			punctuation++
			if c == '(' || c == '[' || c == '{' {
				opening++
			}
		}
		inWord = word
	}
	// Keep a fixed grammar-work bound while allowing punctuation-heavy scripts.
	return words <= 512 && punctuation <= 1024 && opening <= 128
}

// Always append the disable option last, even if a test supplies a loader.
func csrfParse(s string, opts ...parser.Option) (*ast.Program, error) {
	opts = append(opts, parser.WithDisableSourceMaps)
	return parser.ParseFile(nil, "", s, 0, opts...)
}

func csrfLiteral(e ast.Expression) (string, bool) {
	v, ok := e.(*ast.StringLiteral)
	if !ok || len(v.Literal) < 2 || strings.Contains(v.Literal, `\`) {
		return "", false
	}
	return v.Value.String(), true
}

func csrfName(e ast.Expression) bool {
	id, ok := e.(*ast.Identifier)
	return ok && id.Name.String() == "csrfToken"
}

func csrfWriteTarget(e ast.Expression) bool {
	if csrfName(e) {
		return true
	}
	switch v := e.(type) {
	case *ast.DotExpression:
		id, ok := v.Left.(*ast.Identifier)
		return ok && id.Name.String() == "window" && v.Identifier.Name.String() == "csrfToken"
	case *ast.BracketExpression:
		id, ok := v.Left.(*ast.Identifier)
		if !ok || id.Name.String() != "window" {
			return false
		}
		name, ok := v.Member.(*ast.StringLiteral)
		return ok && name.Value.String() == "csrfToken"
	}
	return false
}

// Destructuring is not evaluated. Detect recognized binding targets and veto
// their writes; this iterative scan is bounded like the main AST walk.
func csrfPatternTarget(root ast.Expression) bool {
	stack := []ast.Expression{root}
	for work := 0; len(stack) != 0; work++ {
		if work >= 4096 {
			return true
		}
		e := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if e == nil {
			continue
		}
		if csrfWriteTarget(e) {
			return true
		}
		switch n := e.(type) {
		case *ast.ArrayPattern:
			stack = append(stack, n.Elements...)
			stack = append(stack, n.Rest)
		case *ast.ObjectPattern:
			for _, p := range n.Properties {
				stack = append(stack, p)
			}
			stack = append(stack, n.Rest)
		case *ast.PropertyShort:
			if n.Name.Name.String() == "csrfToken" {
				return true
			}
		case *ast.PropertyKeyed:
			stack = append(stack, n.Value)
		case *ast.SpreadElement:
			stack = append(stack, n.Expression)
		case *ast.Binding:
			stack = append(stack, n.Target)
		case *ast.AssignExpression:
			stack = append(stack, n.Left)
		}
	}
	return false
}

// Walk only AST structures, iteratively and with explicit node/depth limits.
// Uncalled functions are skipped. Direct IIFE bodies and parameter defaults
// are inspected conservatively for recognized writes, never evaluated.
func csrfAST(program *ast.Program, rawFallback bool) (globals, writes, properties []string, ok bool) {
	top := make(map[*ast.VariableStatement]bool)
	for _, statement := range program.Body {
		if label, yes := statement.(*ast.LabelledStatement); yes && rawFallback && label.Label != nil && label.Label.Name.String() == "csrfToken" {
			if body, yes := label.Statement.(*ast.ExpressionStatement); yes {
				if value, valid := csrfLiteral(body.Expression); valid {
					properties = append(properties, value)
				}
			}
		}
		if v, yes := statement.(*ast.VariableStatement); yes {
			top[v] = true
			for _, b := range v.List {
				if !csrfName(b.Target) && csrfPatternTarget(b.Target) {
					return nil, nil, nil, false
				}
				if csrfName(b.Target) {
					value, valid := csrfLiteral(b.Initializer)
					if !valid {
						return nil, nil, nil, false
					}
					globals = append(globals, value)
				}
			}
		}
	}
	type entry struct {
		v         reflect.Value
		depth     int
		inIIFE    bool
		enterIIFE bool
	}
	stack := []entry{{v: reflect.ValueOf(program)}}
	work := 0
	for len(stack) != 0 {
		e := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !e.v.IsValid() {
			continue
		}
		if e.depth > 128 {
			return nil, nil, nil, false
		}
		v := e.v
		if v.Kind() == reflect.Interface {
			if !v.IsNil() {
				stack = append(stack, entry{v: v.Elem(), depth: e.depth, inIIFE: e.inIIFE, enterIIFE: e.enterIIFE})
			}
			continue
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				continue
			}
			work++
			if work > 4096 {
				return nil, nil, nil, false
			}
			switch n := v.Interface().(type) {
			case *ast.CallExpression:
				switch n.Callee.(type) {
				case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
					stack = append(stack, entry{v: reflect.ValueOf(n.Callee), depth: e.depth + 1, inIIFE: true, enterIIFE: true})
				}
			case *ast.FunctionDeclaration:
				if !e.inIIFE && n.Function != nil && n.Function.Name != nil && n.Function.Name.Name.String() == "csrfToken" {
					return nil, nil, nil, false
				}
			case *ast.ClassDeclaration:
				if !e.inIIFE && n.Class != nil && n.Class.Name != nil && n.Class.Name.Name.String() == "csrfToken" {
					return nil, nil, nil, false
				}
			case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
				if !e.enterIIFE {
					continue
				}
			case *ast.VariableStatement:
				if !e.inIIFE && !top[n] {
					for _, b := range n.List {
						if csrfPatternTarget(b.Target) {
							return nil, nil, nil, false
						}
					}
				}
			case *ast.LexicalDeclaration:
				for _, b := range n.List {
					if e.inIIFE {
						continue
					}
					if csrfPatternTarget(b.Target) {
						return nil, nil, nil, false
					}
				}
			case *ast.ForIntoExpression:
				if csrfPatternTarget(n.Expression) {
					return nil, nil, nil, false
				}
			case *ast.ForIntoVar:
				if !e.inIIFE && n.Binding != nil && csrfPatternTarget(n.Binding.Target) {
					return nil, nil, nil, false
				}
			case *ast.ForDeclaration:
				if !e.inIIFE && csrfPatternTarget(n.Target) {
					return nil, nil, nil, false
				}
			case *ast.ForLoopInitializerVarDeclList:
				for _, b := range n.List {
					if e.inIIFE {
						continue
					}
					if csrfPatternTarget(b.Target) {
						return nil, nil, nil, false
					}
				}
			case *ast.AssignExpression:
				if csrfPatternTarget(n.Left) {
					if e.inIIFE || !csrfWriteTarget(n.Left) {
						return nil, nil, nil, false
					}
					value, valid := csrfLiteral(n.Right)
					if n.Operator != token.ASSIGN || !valid {
						return nil, nil, nil, false
					}
					writes = append(writes, value)
				}
			case *ast.UnaryExpression:
				if (n.Operator == token.INCREMENT || n.Operator == token.DECREMENT || n.Operator == token.DELETE) && csrfWriteTarget(n.Operand) {
					return nil, nil, nil, false
				}
			case *ast.PropertyKeyed:
				if e.inIIFE {
					break
				}
				name := csrfName(n.Key)
				if literal, yes := n.Key.(*ast.StringLiteral); yes {
					name = literal.Value.String() == "csrfToken"
				}
				if name && !n.Computed {
					if value, valid := csrfLiteral(n.Value); valid {
						properties = append(properties, value)
					}
				}
			}
			stack = append(stack, entry{v: v.Elem(), depth: e.depth, inIIFE: e.inIIFE})
			continue
		}
		switch v.Kind() {
		case reflect.Struct:
			if v.Type().PkgPath() != "github.com/dop251/goja/ast" {
				continue
			}
			for i := 0; i < v.NumField(); i++ {
				stack = append(stack, entry{v: v.Field(i), depth: e.depth + 1, inIIFE: e.inIIFE})
			}
		case reflect.Slice:
			if v.Len() > 4096 {
				return nil, nil, nil, false
			}
			for i := 0; i < v.Len(); i++ {
				stack = append(stack, entry{v: v.Index(i), depth: e.depth + 1, inIIFE: e.inIIFE})
			}
		}
	}
	return globals, writes, properties, true
}

func csrfASCIILower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

func csrfASCIIAlpha(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

// csrfHTMLAttrs tokenizes tag attributes without inspecting quoted values as
// markup. Duplicate attributes are rejected rather than guessed.
func csrfHTMLAttrs(tag string) (string, map[string]string, bool) {
	i := 0
	for i < len(tag) && !strings.ContainsRune(" \t\r\n\f/", rune(tag[i])) {
		i++
	}
	name := csrfASCIILower(tag[:i])
	attrs := make(map[string]string)
	for i < len(tag) {
		for i < len(tag) && strings.ContainsRune(" \t\r\n\f/", rune(tag[i])) {
			i++
		}
		if i == len(tag) {
			break
		}
		start := i
		for i < len(tag) && !strings.ContainsRune(" \t\r\n\f/=", rune(tag[i])) {
			i++
		}
		if i == start {
			return "", nil, false
		}
		key := csrfASCIILower(tag[start:i])
		if _, ok := attrs[key]; ok {
			return "", nil, false
		}
		for i < len(tag) && strings.ContainsRune(" \t\r\n\f", rune(tag[i])) {
			i++
		}
		value := ""
		if i < len(tag) && tag[i] == '=' {
			i++
			for i < len(tag) && strings.ContainsRune(" \t\r\n\f", rune(tag[i])) {
				i++
			}
			if i == len(tag) {
				return "", nil, false
			}
			if tag[i] == '\'' || tag[i] == '"' {
				q := tag[i]
				i++
				start = i
				for i < len(tag) && tag[i] != q {
					i++
				}
				if i == len(tag) {
					return "", nil, false
				}
				value = tag[start:i]
				i++
			} else {
				start = i
				for i < len(tag) && !strings.ContainsRune(" \t\r\n\f", rune(tag[i])) {
					i++
				}
				value = tag[start:i]
			}
		}
		attrs[key] = html.UnescapeString(value)
	}
	return name, attrs, true
}

func csrfRawEnd(lower, name string, start int) int {
	prefix := "</" + name
	for start < len(lower) {
		j := strings.Index(lower[start:], prefix)
		if j < 0 {
			return -1
		}
		j += start
		end := j + len(prefix)
		if end < len(lower) && strings.ContainsRune(" \t\r\n\f/>", rune(lower[end])) {
			return j
		}
		start = end
	}
	return -1
}

// selectLibraryCSRF selects only static classic-inline global declarations in
// preference to an unambiguous legacy fallback. It never evaluates JavaScript.
func selectLibraryCSRF(page string) (string, error) {
	var globals, fallback []string
	add := func(dst *[]string, value string) {
		*dst = append(*dst, value)
	}
	// ASCII folding preserves every byte offset, unlike Unicode case folding.
	lower := csrfASCIILower(page)
	isHTML := strings.Contains(lower, "<")
	var scripts []string
	if !isHTML {
		scripts = append(scripts, page)
	} else {
		templateDepth := 0
		for i := 0; i < len(page); {
			p := strings.IndexByte(page[i:], '<')
			if p < 0 {
				break
			}
			i += p
			if strings.HasPrefix(lower[i:], "<!--") {
				j := strings.Index(lower[i+4:], "-->")
				if j < 0 {
					return "", libraryError(LibraryUnsupportedResponse)
				}
				i += j + 7
				continue
			}
			// A tag name must start immediately after '<' (or '</').
			if i+1 >= len(page) || !(csrfASCIIAlpha(page[i+1]) || page[i+1] == '!' || page[i+1] == '?' || (page[i+1] == '/' && i+2 < len(page) && csrfASCIIAlpha(page[i+2]))) {
				i++
				continue
			}
			// Find a tag end without treating quoted '>' as markup.
			j, quote := i+1, byte(0)
			for ; j < len(page); j++ {
				c := page[j]
				if quote != 0 {
					if c == quote {
						quote = 0
					}
					continue
				}
				if c == '\'' || c == '"' {
					quote = c
				} else if c == '>' {
					break
				}
			}
			if j == len(page) {
				return "", libraryError(LibraryUnsupportedResponse)
			}
			tag := strings.TrimRight(page[i+1:j], " \t\r\n\f")
			i = j + 1
			if strings.HasPrefix(tag, "!") || strings.HasPrefix(tag, "?") {
				continue
			}
			closing := strings.HasPrefix(tag, "/")
			if closing {
				tag = tag[1:]
			}
			name, attrs, ok := csrfHTMLAttrs(tag)
			if !ok {
				return "", libraryError(LibraryUnsupportedResponse)
			}
			if name == "template" {
				if closing {
					if templateDepth > 0 {
						templateDepth--
					}
				} else {
					templateDepth++
				}
				continue
			}
			if closing {
				continue
			}
			if name == "input" {
				if templateDepth == 0 && attrs["name"] == "csrfToken" {
					if value, ok := attrs["value"]; ok {
						add(&fallback, value)
					}
				}
				continue
			}
			if name == "plaintext" {
				break
			}
			if name != "script" && name != "style" && name != "textarea" && name != "title" && name != "xmp" && name != "iframe" && name != "noembed" && name != "noframes" && name != "noscript" {
				continue
			}
			end := csrfRawEnd(lower, name, i)
			if end < 0 {
				return "", libraryError(LibraryUnsupportedResponse)
			}
			if name == "script" && templateDepth == 0 {
				_, hasSrc := attrs["src"]
				typ := csrfASCIILower(strings.Trim(attrs["type"], " \t\r\n\f"))
				if !hasSrc && (typ == "" || typ == "text/javascript" || typ == "application/javascript") {
					scripts = append(scripts, page[i:end])
				}
			}
			i = end
		}
	}
	var writes []string
	candidates, bytes := 0, 0
	for _, script := range scripts {
		if !strings.Contains(script, "csrfToken") && !strings.Contains(script, `\u`) {
			continue
		}
		candidates++
		bytes += len(script)
		if candidates > 16 || bytes > 128<<10 || !csrfParseBounds(script) {
			return "", libraryError(LibraryUnsupportedResponse)
		}
		program, err := csrfParse(script)
		if err != nil {
			return "", libraryError(LibraryUnsupportedResponse)
		}
		declared, assigned, properties, ok := csrfAST(program, !isHTML)
		if !ok {
			return "", libraryError(LibraryUnsupportedResponse)
		}
		globals = append(globals, declared...)
		writes = append(writes, assigned...)
		fallback = append(fallback, properties...)
	}
	unique := func(values []string) (string, error) {
		v := ""
		for i, s := range values {
			if utf8.RuneCountInString(s) <= 4 || (i != 0 && v != s) {
				return "", libraryError(LibraryUnsupportedResponse)
			}
			v = s
		}
		return v, nil
	}
	if len(globals) != 0 {
		return unique(append(globals, writes...))
	}
	if len(writes) != 0 {
		if _, err := unique(writes); err != nil {
			return "", err
		}
	}
	return unique(append(fallback, writes...))
}

type websiteCookies map[string]*http.Cookie

func validCookie(name, value string) bool {
	if len(name) == 0 || len(name) > 256 || len(value) > 4096 {
		return false
	}
	c := &http.Cookie{Name: name, Value: value}
	return c.Valid() == nil && !strings.ContainsAny(value, "\"\\")
}
func (s websiteCookies) put(c *http.Cookie) error {
	if !validCookie(c.Name, c.Value) || len(c.Path) > 1024 {
		return libraryError(LibraryUnsupportedResponse)
	}
	if c.Path == "" {
		c.Path = "/"
	}
	if !strings.HasPrefix(c.Path, "/") {
		return libraryError(LibraryUnsupportedResponse)
	}
	if c.MaxAge < 0 {
		delete(s, c.Name)
		return nil
	}
	s[c.Name] = c
	total := 0
	for _, v := range s {
		total += len(v.Name) + len(v.Value) + len(v.Path)
	}
	if len(s) > 100 || total > 32768 {
		return libraryError(LibraryUnsupportedResponse)
	}
	return nil
}
func (s websiteCookies) header(req *http.Request) {
	keys := make([]string, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c := s[k]
		p := c.Path
		path := req.URL.Path
		if path != p && !(strings.HasPrefix(path, p) && (strings.HasSuffix(p, "/") || (len(path) > len(p) && path[len(p)] == '/'))) {
			continue
		}
		req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		if c.Name == "session-id" {
			req.Header.Set("x-amzn-sessionid", c.Value)
		}
	}
}
func scopedDomain(domain, suffix string) bool {
	domain = strings.ToLower(strings.TrimPrefix(domain, "."))
	return domain == "amazon."+suffix || domain == "www.amazon."+suffix
}
func (s websiteCookies) absorb(resp *http.Response, suffix string, requestPath string) error {
	for _, raw := range resp.Header.Values("Set-Cookie") {
		c, err := http.ParseSetCookie(raw)
		if err != nil || (c.Domain != "" && !scopedDomain(c.Domain, suffix)) {
			return libraryError(LibraryUnsupportedResponse)
		}
		if c.Path == "" {
			i := strings.LastIndex(requestPath, "/")
			if i <= 0 {
				c.Path = "/"
			} else {
				c.Path = requestPath[:i]
			}
		}
		if err = s.put(c); err != nil {
			return err
		}
	}
	return nil
}
func strictLibraryJSON(body []byte) (map[string]any, error) {
	if !utf8.Valid(body) {
		return nil, libraryError(LibraryUnsupportedResponse)
	}
	d := json.NewDecoder(strings.NewReader(string(body)))
	d.UseNumber()
	n := 0
	v, err := readValue(d, 0, &n)
	if err != nil {
		return nil, libraryError(LibraryUnsupportedResponse)
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, libraryError(LibraryUnsupportedResponse)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, libraryError(LibraryUnsupportedResponse)
	}
	return m, nil
}
func nestedObject(m map[string]any, key string) (map[string]any, bool) {
	v, ok := m[key].(map[string]any)
	return v, ok
}
func exchangeCookies(body []byte, suffix string, s websiteCookies) error {
	root, err := strictLibraryJSON(body)
	if err != nil {
		return err
	}
	r, ok := nestedObject(root, "response")
	if !ok {
		return libraryError(LibraryUnsupportedResponse)
	}
	r, ok = nestedObject(r, "tokens")
	if !ok {
		return libraryError(LibraryUnsupportedResponse)
	}
	r, ok = nestedObject(r, "cookies")
	if !ok || len(r) == 0 {
		return libraryError(LibraryUnsupportedResponse)
	}
	seen := map[string]bool{}
	for domain, v := range r {
		if !scopedDomain(domain, suffix) {
			return libraryError(LibraryUnsupportedResponse)
		}
		arr, ok := v.([]any)
		if !ok {
			return libraryError(LibraryUnsupportedResponse)
		}
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				return libraryError(LibraryUnsupportedResponse)
			}
			name, nok := m["Name"].(string)
			value, vok := m["Value"].(string)
			if !nok || !vok || seen[name] {
				return libraryError(LibraryUnsupportedResponse)
			}
			seen[name] = true
			if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
				value = value[1 : len(value)-1]
			}
			if err = s.put(&http.Cookie{Name: name, Value: value, Path: "/"}); err != nil {
				return err
			}
		}
	}
	if len(s) == 0 {
		return libraryError(LibraryUnsupportedResponse)
	}
	return nil
}
func challenge(body []byte) bool {
	if len(body) > 400 {
		body = body[:400]
	}
	s := strings.ToLower(string(body))
	return strings.Contains(s, "robot check") || strings.Contains(s, "captcha") || strings.Contains(s, "api-services-support@amazon.com")
}
func (c *LibraryClient) request(ctx context.Context, method, path, body, accept, referer string, s websiteCookies, limit int, trace *libraryTrace, raw *libraryRawAction) ([]byte, error) {
	origin := "https://www.amazon." + c.suffix
	req, err := http.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
	if err != nil {
		return nil, libraryError(LibraryUnavailable)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		req.Header.Set("User-Agent", libraryUA)
		req.Header.Set("Referer", referer)
		s.header(req)
	}
	hop := trace.begin(method, path, len(body), s)
	raw.request(req, path, body)
	var resp *http.Response
	var bodyRead []byte
	read := false
	readFailed := false
	defer func() {
		trace.capture(hop, resp, bodyRead, read, limit, s)
		raw.response(resp, path, bodyRead, read, readFailed, limit)
	}()
	resp, err = c.doer.Do(req)
	if err != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return nil, libraryError(LibraryUnavailable)
	}
	if resp == nil {
		return nil, libraryError(LibraryUnavailable)
	}
	if resp.Body == nil {
		return nil, libraryError(LibraryUnsupportedResponse)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, libraryError(LibraryRedirectRejected)
	}
	if resp.StatusCode == 401 {
		return nil, libraryError(LibraryUnauthorized)
	}
	if resp.StatusCode == 429 {
		return nil, libraryError(LibraryRateLimited)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	bodyRead, read, readFailed = data, true, err != nil
	if err != nil || len(data) > limit {
		return nil, libraryError(LibraryUnsupportedResponse)
	}
	if (resp.StatusCode == 200 || resp.StatusCode == 403 || resp.StatusCode == 503) && challenge(data) {
		return nil, libraryError(LibraryChallenge)
	}
	if resp.StatusCode == 403 {
		return nil, libraryError(LibraryForbidden)
	}
	if resp.StatusCode != 200 {
		return nil, libraryError(LibraryUnavailable)
	}
	if err = s.absorb(resp, c.suffix, path); err != nil {
		return nil, err
	}
	return data, nil
}
func (c *LibraryClient) ReadLibrary(ctx context.Context) (*LibraryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s := websiteCookies{}
	trace := c.newTrace()
	raw := beginLibraryRaw(ctx)
	defer raw.close()
	origin := "https://www.amazon." + c.suffix
	form := url.Values{"app_name": {"Audible"}, "app_version": {"4.60"}, "source_token": {c.refresh}, "requested_token_type": {"auth_cookies"}, "source_token_type": {"refresh_token"}, "domain": {".amazon." + c.suffix}}
	data, err := c.request(ctx, "POST", "/ap/exchangetoken/cookies", form.Encode(), "", "", s, 4<<20, trace, raw)
	if err != nil {
		trace.finish(LibraryStageCookieExchange, err, "")
		return nil, libraryStageError(err, LibraryStageCookieExchange)
	}
	if err = exchangeCookies(data, c.suffix, s); err != nil {
		trace.finish(LibraryStageCookieSchema, err, "")
		return nil, libraryStageError(err, LibraryStageCookieSchema)
	}
	for _, cookie := range s {
		trace.addSecret(cookie.Value)
	}
	trace.cookies(s)
	trace.finish(LibraryStageCookieSchema, nil, "accepted")
	token := ""
	for _, path := range []string{libraryPdocs, "/hz/mycd/digital-console/contentlist/booksAll/dateDsc/", "/hz/mycd/myx"} {
		data, err = c.request(ctx, "GET", path, "", "text/html,application/xhtml+xml,*/*", "https://read.amazon."+c.suffix+"/", s, 2<<20, trace, raw)
		if err != nil {
			trace.finish(LibraryStageCSRFPage, err, "")
			return nil, libraryStageError(err, LibraryStageCSRFPage)
		}
		if !utf8.Valid(data) {
			trace.finish(LibraryStageCSRFPage, libraryError(LibraryUnsupportedResponse), "")
			return nil, libraryStageError(libraryError(LibraryUnsupportedResponse), LibraryStageCSRFPage)
		}
		token, err = selectLibraryCSRF(string(data))
		if err != nil {
			return nil, libraryStageError(libraryError(LibraryUnsupportedResponse), LibraryStageCSRFPage)
		}
		if token != "" {
			trace.addSecret(token)
			if len(token) > 4096 || strings.ContainsAny(token, "\\\x00\r\n") {
				trace.finish(LibraryStageCSRFPage, libraryError(LibraryUnsupportedResponse), "")
			} else {
				trace.finish(LibraryStageCSRFPage, nil, "csrf_found")
			}
			break
		}
		snippet := data
		if len(snippet) > 400 {
			snippet = snippet[:400]
		}
		lower := strings.ToLower(string(snippet))
		if strings.Contains(lower, "<html") && (strings.Contains(lower, "ap/signin") || strings.Contains(lower, "sign-in")) {
			trace.finish(LibraryStageCSRFPage, libraryError(LibraryUnauthorized), "")
			return nil, libraryStageError(libraryError(LibraryUnauthorized), LibraryStageCSRFPage)
		}
		trace.finish(LibraryStageCSRFPage, nil, "csrf_missing")
	}
	if token == "" || len(token) > 4096 || strings.ContainsAny(token, "\\\x00\r\n") {
		return nil, libraryStageError(libraryError(LibraryUnsupportedResponse), LibraryStageCSRFPage)
	}
	// url.QueryEscape uses '+' for spaces; Flyleaf percent-encodes spaces as %20.
	encode := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
	post := "activity=GetContentOwnershipData&activityInput=" + encode(libraryInput) + "&csrfToken=" + encode(token)
	data, err = c.request(ctx, "POST", "/hz/mycd/digital-console/ajax", post, "application/json, text/plain, */*", origin+libraryPdocs, s, 4<<20, trace, raw)
	if err != nil {
		trace.finish(LibraryStageCatalogRequest, err, "")
		return nil, libraryStageError(err, LibraryStageCatalogRequest)
	}
	books, err := parseLibrary(data)
	trace.finish(LibraryStageCatalogSchema, err, "accepted")
	if err != nil {
		return nil, libraryStageError(err, LibraryStageCatalogSchema)
	}
	return &LibraryResult{Source: "amazon_website", Experimental: true, Complete: false, Books: books, ObservedAt: c.clock().UTC().Format(time.RFC3339Nano)}, nil
}
func safeLibraryText(s string, maxRunes, maxBytes int) bool {
	if !utf8.ValidString(s) || len(s) > maxBytes || utf8.RuneCountInString(s) > maxRunes {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return false
		}
	}
	return true
}
func parseLibrary(data []byte) ([]LibraryBook, error) {
	root, err := strictLibraryJSON(data)
	if err != nil {
		return nil, libraryCatalogError(LibraryReasonInvalidJSONObject)
	}
	rootTrue := false
	if v, exists := root["success"]; exists {
		b, ok := v.(bool)
		if !ok {
			return nil, libraryCatalogError(LibraryReasonInvalidSuccess)
		}
		if !b {
			return nil, libraryCatalogError(LibraryReasonSuccessFalse)
		}
		rootTrue = true
	}
	items, hasRoot := root["items"]
	var nested any
	hasNested := false
	nestedFalse := false
	if v, exists := root["GetContentOwnershipData"]; exists {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, libraryCatalogError(LibraryReasonInvalidWrapper)
		}
		nested, hasNested = m["items"]
		if success, exists := m["success"]; exists {
			b, ok := success.(bool)
			if !ok {
				return nil, libraryCatalogError(LibraryReasonInvalidSuccess)
			}
			if !b {
				if !rootTrue {
					return nil, libraryCatalogError(LibraryReasonSuccessFalse)
				}
				nestedFalse = true
				// An additional explicit rejection is not covered by the exception.
				for _, obj := range []map[string]any{root, m} {
					for key := range obj {
						k := strings.ToLower(key)
						if strings.Contains(k, "error") || strings.Contains(k, "reject") || strings.Contains(k, "fail") || strings.Contains(k, "status") || (k == "success" && key != "success") {
							return nil, libraryCatalogError(LibraryReasonSuccessFalse)
						}
					}
				}
			}
		}
	}
	if hasRoot && hasNested {
		return nil, libraryCatalogError(LibraryReasonAmbiguousItems)
	}
	if !hasRoot && !hasNested {
		return nil, libraryCatalogError(LibraryReasonMissingItems)
	}
	if hasNested {
		items = nested
	}
	arr, ok := items.([]any)
	if !ok {
		return nil, libraryCatalogError(LibraryReasonInvalidItems)
	}
	if nestedFalse && (!hasNested || len(arr) == 0) {
		return nil, libraryCatalogError(LibraryReasonSuccessFalse)
	}
	if len(arr) > 1000 {
		return nil, libraryCatalogError(LibraryReasonItemsLimit)
	}
	books := make([]LibraryBook, 0, len(arr))
	seen := map[string]bool{}
	for _, v := range arr {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, libraryCatalogError(LibraryReasonInvalidItem)
		}
		asin, ok := m["asin"].(string)
		if !ok || asin == "" || !safeLibraryText(asin, 1024, 4096) {
			return nil, libraryCatalogError(LibraryReasonInvalidASIN)
		}
		if seen[asin] {
			return nil, libraryCatalogError(LibraryReasonDuplicateASIN)
		}
		seen[asin] = true
		title := "Untitled document"
		if v, exists := m["title"]; exists {
			title, ok = v.(string)
			if !ok || !safeLibraryText(title, 512, 2048) {
				return nil, libraryCatalogError(LibraryReasonInvalidTitle)
			}
		}
		books = append(books, LibraryBook{ASIN: asin, Title: title})
	}
	return books, nil
}

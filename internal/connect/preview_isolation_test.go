package connect

import (
	"net/http"
	"strings"
	"testing"

	"kindlesyncer/internal/config"
)

func TestPreviewTLS10IdentifierNoMappingOrObserver(t *testing.T) {
	f := newPreviewWire(t)
	h, _, c, s := previewReal(t, f, "A")
	mappingCalls, dataCalls := 0, 0
	h.options.SetMappings = func([]config.BookMapping) error { mappingCalls++; return nil }
	h.options.Mappings = func() []config.BookMapping { mappingCalls++; return nil }
	h.options.Data = http.HandlerFunc(func(http.ResponseWriter, *http.Request) { dataCalls++ })
	w := request(h, "POST", "/api/sync/preview", `{"native_document_id":"AbCd123456","kosync_document":"hash_1"}`, c, s, nil)
	if w.Code != 200 || mappingCalls != 0 || dataCalls != 0 {
		t.Fatalf("status=%d mapping=%d observer=%d", w.Code, mappingCalls, dataCalls)
	}
	calls := f.snapshot()
	if len(calls) != 2 || !strings.Contains(calls[0], "key=AbCd123456") || !strings.HasPrefix(calls[1], "GET /syncs/progress/hash_1 ") {
		t.Fatal(calls)
	}
}

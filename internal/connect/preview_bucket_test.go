package connect

import "testing"

func TestPreviewSharesNativeAttemptBucketBothDirections(t *testing.T) {
	f := newPreviewWire(t)
	h, _, c, s := previewReal(t, f, "A")
	if w := request(h, "POST", probePath, probeBody, c, s, nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := request(h, "POST", "/api/sync/preview", previewWireBody, c, s, nil); w.Code != 429 {
		t.Fatal(w.Code, w.Body)
	}
	calls := f.snapshot()
	if len(calls) != 1 {
		t.Fatal(calls)
	}
}

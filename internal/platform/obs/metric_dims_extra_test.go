package obs

import "testing"

func TestExtraRowsDropListedDimensions(t *testing.T) {
	for _, tc := range []struct {
		name string
		dim  Dim
	}{{"http.requests", Dim{"operation", "o"}}, {"http.requests", Dim{"method", "GET"}}, {"consumer_catchup_needed_total", Dim{"reason", "gap"}},
		{"queue_claimed_total", Dim{"route", "r"}}, {"flag_evaluations", Dim{"flag", "k"}}} {
		keys, _ := emitDims(t, tc.name, false, tc.dim)
		if len(keys) != 0 {
			t.Errorf("%s: %s kept, dimensions %v", tc.name, tc.dim.Key, keys)
		}
	}
}

func TestExtraRowsEmptyQueueIsDropped(t *testing.T) {
	keys, _ := emitDims(t, "queue_claim_errors_total", false, Dim{"queue", ""})
	if len(keys) != 0 {
		t.Fatalf("empty queue became a dimension: %v", keys)
	}
}

func TestExtraRowsStayAtStandard(t *testing.T) {
	for name := range docTable {
		if _, ok := docLevel[name]; ok {
			continue
		}
		if DefaultEnabled(name, Minimal) || !DefaultEnabled(name, Standard) {
			t.Errorf("%s: want off at Minimal and on at Standard", name)
		}
	}
}

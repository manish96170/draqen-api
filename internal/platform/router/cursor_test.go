package router

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestCursorRoundTrip(t *testing.T) {
	for _, sort := range []any{"2026-01-02T03:04:05Z", json.Number("42"), nil} {
		in := Cursor{Sort: sort, ID: "0190a1b2-0000-7000-8000-000000000001", Order: "updated_at", Dir: "desc"}
		tok, err := EncodeCursor(in, `{"x":1}`)
		if err != nil || len(tok) > maxCursorLen || strings.ContainsAny(tok, "+/=") {
			t.Fatalf("%q %v", tok, err)
		}
		got, err := DecodeCursor(tok, `{"x":1}`, "updated_at", "desc")
		if err != nil || got != in {
			t.Fatalf("round trip %v: %+v %v", sort, got, err)
		}
	}
}

func TestCursorMismatchAndTamper(t *testing.T) {
	tok, _ := EncodeCursor(Cursor{Sort: "a", ID: "i", Order: "created_at", Dir: "asc"}, "f1")
	for name, args := range map[string][3]string{"filter": {"f2", "created_at", "asc"}, "order": {"f1", "updated_at", "asc"}, "dir": {"f1", "created_at", "desc"}} {
		err := decodeErr(tok, args)
		if err == nil || err.MessageKey != "error.cursor_mismatch" || err.Code != apperr.CodeValidationFailed || err.Fields[0].Path != "after" {
			t.Errorf("%s: %+v", name, err)
		}
	}
	forge := func(m map[string]any) string { b, _ := json.Marshal(m); return base64.RawURLEncoding.EncodeToString(b) }
	h := FilterHash("f1", "created_at", "asc")
	k := []any{"a", "i"}
	bad := []string{"", "!!!", "e30", forge(map[string]any{"v": 2, "k": k, "o": "created_at", "dir": "asc", "f": h}),
		forge(map[string]any{"v": 1, "k": []any{"a"}, "o": "created_at", "dir": "asc", "f": h}),
		forge(map[string]any{"v": 1, "k": []any{1, 2}, "o": "created_at", "dir": "asc", "f": h}),
		forge(map[string]any{"v": 1, "k": []any{[]int{1}, "i"}, "o": "created_at", "dir": "asc", "f": h}),
		forge(map[string]any{"v": 1, "k": k, "o": "created_at", "dir": "sideways", "f": h}),
		forge(map[string]any{"v": 1, "k": k, "o": "created_at", "dir": "asc", "f": h, "extra": 1}),
		base64.RawURLEncoding.EncodeToString([]byte(`{"v":1}{"v":1}`)), strings.Repeat("a", 513)}
	for _, tok := range bad {
		if err := decodeErr(tok, [3]string{"f1", "created_at", "asc"}); err == nil || err.MessageKey != "error.cursor_invalid" {
			t.Errorf("%.40q: %+v", tok, err)
		}
	}
	if _, err := EncodeCursor(Cursor{ID: "i", Order: "o", Dir: "up"}, ""); err == nil {
		t.Fatal("bad dir encoded")
	}
}

func decodeErr(tok string, a [3]string) *apperr.Error {
	_, err := DecodeCursor(tok, a[0], a[1], a[2])
	e, _ := err.(*apperr.Error)
	return e
}

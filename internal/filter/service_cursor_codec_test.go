package filter

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNumericCursorCodec(t *testing.T) {
	for _, in := range []any{"1.5", "0", "42.00", json.Number("3.25")} {
		got, ok := CodecNumeric.decode(in)
		if !ok || got.(string) == "" {
			t.Fatalf("%#v was rejected", in)
		}
	}
	for _, in := range []any{"1e3", "NaN", "Inf", "+1", "01", ".5", "1.", strings.Repeat("1", maxCursorDecimalLen+1)} {
		if _, ok := CodecNumeric.decode(in); ok {
			t.Fatalf("%q was accepted", in)
		}
	}
}

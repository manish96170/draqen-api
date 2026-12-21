package customers

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// sameDescription is the no-op test of a description: an absent, null or empty description are one value, and the text is compared trimmed; the
// editor document is compared as JSON (key order and spacing do not count).
func sameDescription(a, b *RichText) bool {
	na, nb := normRich(a), normRich(b)
	return na.Text == nb.Text && sameJSON(na.JSON, nb.JSON)
}

func normRich(r *RichText) RichText {
	if r == nil {
		return RichText{}
	}
	return RichText{JSON: r.JSON, Text: strings.TrimSpace(r.Text)}
}

func sameJSON(a, b json.RawMessage) bool {
	if len(bytes.TrimSpace(a)) == 0 || string(bytes.TrimSpace(a)) == "null" {
		a = nil
	}
	if len(bytes.TrimSpace(b)) == 0 || string(bytes.TrimSpace(b)) == "null" {
		b = nil
	}
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	x, ok1 := decodeExact(a)
	y, ok2 := decodeExact(b)
	if !ok1 || !ok2 {
		return false // when in doubt, changed
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return bytes.Equal(xa, ya)
}

// decodeExact decodes with numbers kept as their text (json.Number), so large integers never collide through float64; 1 and 1.0 stay different (a harmless extra write).
func decodeExact(raw json.RawMessage) (any, bool) {
	if !json.Valid(raw) {
		return nil, false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil, false
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) { // anything after the value (a stray delimiter, a second value) cannot be proved equal
		return nil, false
	}
	return v, true
}

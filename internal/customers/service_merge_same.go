package customers

import (
	"bytes"
	"encoding/json"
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
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return bytes.Equal(xa, ya)
}

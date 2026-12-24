package customers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
)

// Canonical is the canonical JSON of RULE-57: {"as_of":..,"base":..,"rates":{..}}, keys in this (alphabetical) order, rates sorted by currency code,
// every rate its canonical decimal as a JSON number (no exponent, no trailing zeros), compact, an absent as_of as "". Two tables with the same
// content give the same bytes whatever the order they were built in.
func (t Table) Canonical() string {
	codes := make([]string, 0, len(t.Rates))
	for c := range t.Rates {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	var b strings.Builder
	b.WriteString(`{"as_of":`)
	b.Write(jsonString(t.AsOf))
	b.WriteString(`,"base":`)
	b.Write(jsonString(t.Base))
	b.WriteString(`,"rates":{`)
	for i, c := range codes {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(jsonString(c))
		b.WriteByte(':')
		b.WriteString(t.Rates[c].String())
	}
	b.WriteString(`}}`)
	return b.String()
}

func jsonString(s string) []byte {
	raw, _ := json.Marshal(s)
	return raw
}

// Version is fx_version: the first 12 hex characters of the SHA-256 of Canonical. The canonical JSON has its object keys sorted alphabetically at every
// level (as_of, base, rates; the currency codes inside rates), no whitespace, as_of as "" when absent and every rate as its canonical decimal; the pinned
// vector of TestVersionPinnedHash fixes it for good.
func (t Table) Version() string {
	sum := sha256.Sum256([]byte(t.Canonical()))
	return hex.EncodeToString(sum[:])[:12]
}

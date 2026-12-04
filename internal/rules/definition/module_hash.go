package definition

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/manish96170/draqen-api/internal/rules"
)

// Canonical returns the canonical form used for the definition hash: UTF-8 JSON without whitespace, object keys sorted by
// byte order, strings escaped as RFC 8785 does, numbers normalized by normalizeNumber (equal values, equal text). It is NOT RFC 8785 (key order is by UTF-8
// bytes, not UTF-16 units; numbers are not in ES6 form). It refuses input that two readers could read differently: invalid
// UTF-8, unpaired surrogate escapes, duplicate keys, syntax errors and trailing data.
func Canonical(raw []byte) ([]byte, error) {
	if err := strictCheck(raw); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := writeCanonical(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeCanonical(buf *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeString(buf, k); err != nil {
				return err
			}
			buf.WriteByte(':')
			if err := writeCanonical(buf, x[k]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	case []any:
		buf.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonical(buf, e); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case string:
		return writeString(buf, x)
	case json.Number:
		n, err := normalizeNumber(x.String())
		if err != nil {
			return err
		}
		buf.WriteString(n)
	case bool, nil:
		b, _ := json.Marshal(x)
		buf.Write(b)
	}
	return nil
}

// writeString escapes only what JSON requires (quote, backslash, controls), as RFC 8785 does, so the canonical form is
// never longer than the document it comes from (no HTML escaping, no U+2028 escaping).
func writeString(buf *bytes.Buffer, s string) error {
	buf.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			buf.WriteByte('\\')
			buf.WriteRune(r)
		case r == '\n':
			buf.WriteString(`\n`)
		case r == '\r':
			buf.WriteString(`\r`)
		case r == '\t':
			buf.WriteString(`\t`)
		case r == '\b':
			buf.WriteString(`\b`)
		case r == '\f':
			buf.WriteString(`\f`)
		case r < 0x20:
			fmt.Fprintf(buf, `\u%04x`, r)
		default:
			buf.WriteRune(r)
		}
	}
	buf.WriteByte('"')
	return nil
}

// Hash is the lower-case hex sha256 of Canonical(raw). It is only comparable with hashes produced by this function.
func Hash(raw []byte) (string, error) {
	c, err := Canonical(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(c)
	return hex.EncodeToString(sum[:]), nil
}

// HashOf hashes a decoded definition through Encode. Decode accepts only documents that re-encode to the same canonical
// form, so Hash(raw) == HashOf(Decode(raw)) for every accepted raw.
func HashOf(d rules.Definition) (string, error) {
	b, err := Encode(d)
	if err != nil {
		return "", err
	}
	return Hash(b)
}

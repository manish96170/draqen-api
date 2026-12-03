package audit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// ErrNotCanonical is returned for a value the canonical encoder refuses (a float, an unknown type, too deep): the chain never hashes a form it
// cannot reproduce byte for byte.
var ErrNotCanonical = errors.New("audit: value has no canonical form")

const maxDepth = 8

// TimeLayout is the one timestamp form inside a hash: UTC, six fractional digits (the precision of timestamptz).
const TimeLayout = "2006-01-02T15:04:05.000000Z"

// canonJSON writes v as RFC 8785 canonical JSON restricted to what audit data holds: objects, arrays, strings, booleans, null and integers.
// A number with a fraction or an exponent is refused because its ES6 form is not reproduced here (audit metadata holds only {"v":1}).
func canonJSON(b *bytes.Buffer, v any, depth int) error {
	if depth > maxDepth {
		return ErrNotCanonical
	}
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case string:
		canonString(b, x)
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case json.Number:
		n, err := integerOf(x)
		if err != nil {
			return err
		}
		b.WriteString(strconv.FormatInt(n, 10))
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := canonJSON(b, e, depth+1); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case map[string]any:
		return canonObject(b, x, depth)
	default:
		return fmt.Errorf("%w: %T", ErrNotCanonical, v)
	}
	return nil
}

// integerOf reads a JSON number that PostgreSQL's jsonb may have kept in another spelling (1.0, 1.00, 1e0, 10e-1: jsonb equals them to 1, and
// audit.check_metadata accepts them) and returns its integer value. Anything else, a fraction or a value beyond 2^53, has no canonical form here.
func integerOf(x json.Number) (int64, error) {
	if i := strings.IndexAny(string(x), "eE"); i >= 0 {
		if e, err := strconv.Atoi(string(x)[i+1:]); err != nil || e > 30 || e < -30 {
			return 0, fmt.Errorf("%w: number %q", ErrNotCanonical, string(x))
		}
	}
	r, ok := new(big.Rat).SetString(string(x))
	if len(x) > 40 || !ok || !r.IsInt() || r.Num().CmpAbs(big.NewInt(1<<53)) > 0 {
		return 0, fmt.Errorf("%w: number %q", ErrNotCanonical, string(x))
	}
	return r.Num().Int64(), nil
}

func canonObject(b *bytes.Buffer, m map[string]any, depth int) error {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return lessUTF16(keys[i], keys[j]) })
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		canonString(b, k)
		b.WriteByte(':')
		if err := canonJSON(b, m[k], depth+1); err != nil {
			return err
		}
	}
	b.WriteByte('}')
	return nil
}

func lessUTF16(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

// canonString is the RFC 8785 string form: only quote, backslash and C0 controls are escaped, every other rune is written as UTF-8. Invalid
// UTF-8 is written as U+FFFD (what range yields), so two inputs never hash alike unless they print alike.
func canonString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20:
			fmt.Fprintf(b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

func hexOrNil(h []byte) any {
	if h == nil {
		return nil
	}
	return hex.EncodeToString(h)
}

func tsString(t time.Time) string { return t.UTC().Format(TimeLayout) }

// sum is sha256 of the parts in order.
func sum(parts ...[]byte) []byte {
	h := sha256.New()
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

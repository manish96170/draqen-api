package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Redacted replaces the value of a secret-like key or a token-shaped string in before and after (06 12.2a, F22 RULE-4).
const Redacted = "[redacted]"

// MaxPayloadBytes is the bound of before and after as PostgreSQL prints them (jsonb text); audit.write refuses a larger value.
const MaxPayloadBytes = 16 << 10

// secretKeyParts are matched inside a key lower-cased with "_", "-", "." and spaces removed. The database check of audit.write (the second line of
// defence) matches a subset of this list, so a value that passes the Go redactor always passes it.
var secretKeyParts = []string{"password", "passwd", "pwd", "passphrase", "secret", "token", "apikey", "authorization", "bearer", "cookie", "privatekey",
	"signingkey", "configenc", "credential"}

var secretValue = regexp.MustCompile(`^(?:(?i:bearer|basic)\s+\S{8,}|eyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]*|[sr]k_(?:live|test)_[A-Za-z0-9]{8,}|` +
	`gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|xox[abprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16})$|-----BEGIN [A-Z ]*PRIVATE KEY-----`)

var keyStrip = strings.NewReplacer("_", "", "-", "", ".", "", " ", "")

func secretKey(k string) bool {
	n := strings.ToLower(keyStrip.Replace(k))
	for _, p := range secretKeyParts {
		if strings.Contains(n, p) {
			return true
		}
	}
	return false
}

// text makes s storable: invalid UTF-8 and NUL (which PostgreSQL text and jsonb refuse) become U+FFFD.
func text(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	return strings.ReplaceAll(s, "\x00", "\uFFFD")
}

// Cut truncates s to n characters (the unit of char_length) after text().
func Cut(s string, n int) string {
	s = text(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// walk returns v with secrets replaced, numbers without a canonical form written as strings and containers deeper than the canonical encoder
// allows replaced by "[truncated]". depth is the level of v inside the payload row (before and after sit at level 1).
func walk(v any, depth int) any {
	switch x := v.(type) {
	case map[string]any:
		if depth >= maxDepth {
			return "[truncated]"
		}
		o := make(map[string]any, len(x))
		for k, e := range x {
			if secretKey(k) {
				o[text(k)] = Redacted
			} else {
				o[text(k)] = walk(e, depth+1)
			}
		}
		return o
	case []any:
		if depth >= maxDepth {
			return "[truncated]"
		}
		o := make([]any, len(x))
		for i, e := range x {
			o[i] = walk(e, depth+1)
		}
		return o
	case string:
		if secretValue.MatchString(x) {
			return Redacted
		}
		return text(x)
	case json.Number:
		if n, err := integerOf(x); err == nil {
			return n
		}
		return Cut(x.String(), 64)
	}
	return v
}

// textSize is the length of canonical JSON as jsonb prints it: one space after every ':' and ',' outside a string.
func textSize(c []byte) int {
	n, in, esc := len(c), false, false
	for _, b := range c {
		switch {
		case esc:
			esc = false
		case in && b == '\\':
			esc = true
		case b == '"':
			in = !in
		case !in && (b == ':' || b == ','):
			n++
		}
	}
	return n
}

// Redact returns the stored form of one before or after value: canonical JSON with secrets replaced by "[redacted]". A value that does not fit
// MaxPayloadBytes is replaced by {"_truncated":true,"bytes":N,"keys":[...]} (the metadata flag of F22 RULE-4 is not possible: audit.check_metadata
// takes ids and enums only). An empty input is NULL (nil, nil). Input that is not one JSON value is an error.
func Redact(raw json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("audit: payload is not JSON: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("audit: payload holds more than one JSON value")
	}
	v = walk(v, 1)
	var b bytes.Buffer
	if err := canonJSON(&b, v, 1); err != nil {
		return nil, err
	}
	if textSize(b.Bytes()) <= MaxPayloadBytes {
		return b.Bytes(), nil
	}
	m := map[string]any{"_truncated": true, "bytes": int64(len(raw)), "keys": topKeys(v)}
	b.Reset()
	if err := canonJSON(&b, m, 1); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func topKeys(v any) []any {
	m, _ := v.(map[string]any)
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, Cut(k, 64))
	}
	sort.Strings(ks)
	out := make([]any, 0, 50)
	for i, k := range ks {
		if i == 50 {
			break
		}
		out = append(out, k)
	}
	return out
}

package objectstore

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func bad(op, detail string) error { return ports.Invalid("objectstore", op, detail) }

// ValidateBucket accepts only the five logical buckets.
func ValidateBucket(b Bucket) error {
	for _, k := range Buckets() {
		if b == k {
			return nil
		}
	}
	return bad("bucket", "unknown bucket")
}

// ValidateKey applies the key rules of doc.go. Unicode, "+" and spaces are legal (portability.md 7.1 key charset case).
func ValidateKey(key string) error {
	if key == "" || len(key) > MaxKeyBytes || !utf8.ValidString(key) || strings.HasPrefix(key, "/") {
		return bad("key", "empty, too long, not UTF-8 or leading slash")
	}
	for _, r := range key {
		if unicode.IsControl(r) {
			return bad("key", "control character")
		}
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "." || seg == ".." {
			return bad("key", "dot segment")
		}
	}
	return nil
}

// ValidateTTL requires 0 < ttl <= MaxPresignTTL.
func ValidateTTL(ttl time.Duration) error {
	if ttl <= 0 || ttl > MaxPresignTTL {
		return bad("ttl", "out of range")
	}
	return nil
}

// ValidateRange checks a Range.
func ValidateRange(r *Range) error {
	if r != nil && (r.Start < 0 || (r.End >= 0 && r.End < r.Start)) {
		return bad("range", "invalid byte range")
	}
	return nil
}

// ValidateConstraints requires MaxBytes > 0 and a 64-char lower-case hex SHA256 when present.
func ValidateConstraints(c Constraints) error {
	if c.MaxBytes <= 0 {
		return bad("constraints", "MaxBytes must be > 0")
	}
	if c.SHA256 != "" {
		if len(c.SHA256) != 64 || strings.Trim(c.SHA256, "0123456789abcdef") != "" {
			return bad("constraints", "SHA256 must be 64 lower-case hex characters")
		}
	}
	return nil
}

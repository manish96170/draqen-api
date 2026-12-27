package search

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

var issueKey = regexp.MustCompile(`(?i)^#?([a-z][a-z0-9]{1,9})[ -](\d{1,9})$`)
var compactKey = regexp.MustCompile(`(?i)^#?([a-z][a-z]*)(\d{1,9})$`)
var numberKey = regexp.MustCompile(`^#?(\d{1,9})$`)

const maxKeyBytes = 64

// Key is a parsed issue shorthand. TeamKey is empty only for a number resolved
// under the caller's explicit team scope.
type Key struct {
	TeamKey string
	Number  int64
}

func ParseKey(raw string, teamID *uuid.UUID) (Key, bool) {
	if len(raw) > maxKeyBytes {
		return Key{}, false
	}
	text := strings.TrimSpace(raw)
	if m := issueKey.FindStringSubmatch(text); m != nil {
		n, _ := strconv.ParseInt(m[2], 10, 64)
		return Key{TeamKey: strings.ToUpper(m[1]), Number: n}, true
	}
	// A separator makes digit-bearing team keys unambiguous. The compact form
	// deliberately stops a team key at its first digit: dq123 is DQ-123.
	if m := compactKey.FindStringSubmatch(text); m != nil {
		n, _ := strconv.ParseInt(m[2], 10, 64)
		return Key{TeamKey: strings.ToUpper(m[1]), Number: n}, true
	}
	if m := numberKey.FindStringSubmatch(text); m != nil && teamID != nil && *teamID != uuid.Nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return Key{Number: n}, true
	}
	return Key{}, false
}

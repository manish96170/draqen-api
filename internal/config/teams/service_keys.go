package teams

import (
	"regexp"
	"strings"
)

var keyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

// reservedKeys are the words the F03 RULE-6 list names; the doc ends its list with "...", so more words need the owner's list (open question).
var reservedKeys = map[string]bool{"API": true, "NEW": true, "ALL": true, "ME": true, "SYNC": true}

// NormalizeKey upper-cases and validates a key (RULE-6): ErrBadKey for the pattern, ErrKeyReserved for a reserved word.
func NormalizeKey(in string) (string, error) {
	k := strings.ToUpper(strings.TrimSpace(in))
	if !keyPattern.MatchString(k) {
		return "", ErrBadKey
	}
	if reservedKeys[k] {
		return "", ErrKeyReserved
	}
	return k, nil
}

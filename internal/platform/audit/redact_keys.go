package audit

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// secretKeyParts is the ONE list of key parts that name a secret. A key is folded first (foldKey), then a key that contains a part is a secret key.
// Migration 810 repeats the list in audit.secret_key (the database check for a caller that skips this redactor); TestSecretKeyPartsEqualTheSQLList parses both
// and fails when the sets differ, and the dbtest compares the two functions on homoglyph, fullwidth and invisible-character keys.
var secretKeyParts = []string{"password", "passwd", "pwd", "passphrase", "secret", "token", "apikey", "authorization", "bearer", "cookie", "privatekey",
	"signingkey", "configenc", "credential"}

// stripped reports a rune that foldKey removes: a separator or an invisible format character (the class of audit.secret_key).
func stripped(r rune) bool {
	return r == '-' || r == '_' || r == '.' || r == ' ' || r == 0xAD || (r >= 0x200B && r <= 0x200F) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2060 && r <= 0x2064) || r == 0xFEFF
}

// foldKey is NFKC (fullwidth and compatibility letters become ASCII), then ASCII lower case (locale-free, as the SQL translate), then the stripped runes removed.
func foldKey(k string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case stripped(r):
			return -1
		case r >= 'A' && r <= 'Z':
			return r + 32
		}
		return r
	}, norm.NFKC.String(k))
}

// mixedScript is true for a key that mixes ASCII letters with Greek or Cyrillic letters, which NFKC keeps apart from the ASCII ones they resemble
// (a Cyrillic "е" in "token"): such a key counts as secret-like. A key written entirely in one script is not affected.
func mixedScript(k string) bool {
	ascii, other := false, false
	for _, r := range norm.NFKC.String(k) {
		ascii = ascii || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		other = other || (r >= 0x370 && r <= 0x52F)
	}
	return ascii && other
}

func secretKey(k string) bool {
	n := foldKey(k)
	for _, p := range secretKeyParts {
		if strings.Contains(n, p) {
			return true
		}
	}
	return mixedScript(k)
}

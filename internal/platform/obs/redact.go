package obs

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

const (
	redacted    = "[redacted]"
	omitted     = "[omitted]"
	maxStringLn = 4096
)

var (
	reUserinfo = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*://)[^/\s?#]*@`)
	reQuery    = regexp.MustCompile(`\?[\w.~%\-\[\]]+=[^\s"'<>#]*`)
	reKV       = regexp.MustCompile(`(?i)("?\b(?:password|passwd|pwd|passphrase|secret|token|api[_\-]?key|access[_\-]?key|private[_\-]?key|authorization|cookie|credential)s?"?)\s*[:=]\s*("(?:[^"\\]|\\.)*"|'[^']*'|[^\s,;&}]+)`)
	reBearer   = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=\-]{6,}`)
	reJWT      = regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{4,}\.[A-Za-z0-9_\-]{4,}\.?[A-Za-z0-9_\-]*`)
	reKeyed    = regexp.MustCompile(`\b(?:sk|pk|rk|whsec|ghp|gho|ghs|ghu|github_pat|glpat|xox[abpr])[_\-][A-Za-z0-9_\-]{10,}|\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)
	reHex      = regexp.MustCompile(`\b[A-Fa-f0-9]{32,}\b`)
	reEmail    = regexp.MustCompile(`[A-Za-z0-9._+'\-]+(?:@|%40)[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}`)
)

var secretKeys = []string{"password", "passwd", "pwd", "passphrase", "secret", "token", "apikey", "accesskey", "privatekey",
	"authorization", "cookie", "credential", "dsn", "connectionstring", "signature", "otp", "passcode", "bearer"}

var omitKeys = []string{"payload", "body", "rawbody", "content"}

func normKey(k string) string {
	return strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(strings.ToLower(k))
}

func keyHas(k string, set []string) bool {
	n := normKey(k)
	for _, s := range set {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}

// HashEmail is the stable pseudonym that replaces an address in logs: "email:" plus 12 hex chars of SHA-256 of the lower-cased address.
func HashEmail(addr string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(addr))))
	return "email:" + hex.EncodeToString(h[:6])
}

// RedactString applies every text rule: URL userinfo, query strings, key=value secrets, bearer and JWT tokens, vendor key prefixes,
// long hex strings and e-mail addresses (hashed). Over-long input is truncated first (fail closed on size).
func RedactString(s string) string {
	if len(s) > maxStringLn {
		s = s[:maxStringLn] + "...[truncated]"
	}
	s = reUserinfo.ReplaceAllString(s, "${1}"+redacted+"@")
	s = reQuery.ReplaceAllString(s, "?"+redacted)
	s = reBearer.ReplaceAllString(s, "${1} "+redacted)
	s = reKV.ReplaceAllString(s, "${1}="+redacted)
	s = reJWT.ReplaceAllString(s, redacted)
	s = reKeyed.ReplaceAllString(s, redacted)
	s = reHex.ReplaceAllString(s, redacted)
	return reEmail.ReplaceAllStringFunc(s, HashEmail)
}

// redactField redacts v given the key it is stored under: secret keys and omitted keys never reveal the value.
func redactField(key string, v any, depth int) any {
	switch {
	case keyHas(key, secretKeys):
		return redacted
	case keyHas(key, omitKeys):
		return omitted
	case strings.Contains(normKey(key), "email"):
		if s, ok := v.(string); ok {
			return HashEmail(s)
		}
		return redacted
	}
	return redactValue(v, depth)
}

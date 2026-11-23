package obs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	reQuery    = regexp.MustCompile(`([?#])[\w.~%\-\[\]]+=[^\s"'<>]*`)
	reHeader   = regexp.MustCompile(`(?i)\b(set-cookie|cookie|proxy-authorization|authorization|x-api-key)\b"?\s*[:=]\s*[^\r\n]*`)
	reDraqen   = regexp.MustCompile(`\bdq[a-z]{0,2}_[A-Za-z0-9_\-]{6,}`)
	reKV       = regexp.MustCompile(`(?i)("?\b(?:password|passwd|pwd|passphrase|secret|token|api[_\-]?key|access[_\-]?key|private[_\-]?key|authorization|cookie|credential)s?"?)\s*[:=]\s*("(?:[^"\\]|\\.)*"|'[^']*'|[^\s,;&}]+)`)
	reBearer   = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=\-]{6,}`)
	reJWT      = regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{4,}\.[A-Za-z0-9_\-]{4,}\.?[A-Za-z0-9_\-]*`)
	reKeyed    = regexp.MustCompile(`\b(?:sk|pk|rk|whsec|whsk|ghp|gho|ghs|ghu|github_pat|glpat|xox[abpr])[_\-][A-Za-z0-9_\-]{10,}|\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)
	reHex      = regexp.MustCompile(`\b[A-Fa-f0-9]{32,}\b`)
	reEmail    = regexp.MustCompile(`[A-Za-z0-9._+'\-]+(?:@|%40)[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}`)
)

// HashEmail (unapproved addition) is the stable pseudonym that replaces an address in logs: "email:" plus 12 hex chars of SHA-256 of the lower-cased address.
func HashEmail(addr string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(addr))))
	return "email:" + hex.EncodeToString(h[:6])
}

// RedactString (unapproved addition) applies every text rule: URL userinfo, query strings and fragments, cookie and authorization headers, Draqen dq_ keys, nested JSON text, key=value secrets, bearer and JWT tokens, vendor key prefixes,
// long hex strings and e-mail addresses (hashed). Over-long input is truncated first (fail closed on size).
func RedactString(s string) string {
	if len(s) > maxStringLn {
		s = s[:maxStringLn] + "...[truncated]"
	}
	if j, ok := redactJSONText(s); ok {
		return j
	}
	s = reUserinfo.ReplaceAllString(s, "${1}"+redacted+"@")
	s = reQuery.ReplaceAllString(s, "${1}"+redacted)
	s = reHeader.ReplaceAllString(s, "${1}="+redacted)
	s = reDraqen.ReplaceAllString(s, redacted)
	s = reBearer.ReplaceAllString(s, "${1} "+redacted)
	s = reKV.ReplaceAllString(s, "${1}="+redacted)
	s = reJWT.ReplaceAllString(s, redacted)
	s = reKeyed.ReplaceAllString(s, redacted)
	s = reHex.ReplaceAllString(s, redacted)
	return reEmail.ReplaceAllStringFunc(s, HashEmail)
}

// redactJSONText redacts a JSON object or array by key and value when s parses as one (nested JSON in a string field).
func redactJSONText(s string) (string, bool) {
	t := strings.TrimSpace(s)
	if len(t) < 2 || (t[0] != '{' && t[0] != '[') {
		return "", false
	}
	var v any
	if json.Unmarshal([]byte(t), &v) != nil {
		return "", false
	}
	b, err := json.Marshal(redactValue(v, 0))
	return string(b), err == nil
}

package obs

import (
	"errors"
	"fmt"
	"strings"
)

var secretKeys = []string{"password", "passwd", "pwd", "passphrase", "secret", "token", "apikey", "accesskey", "privatekey",
	"authorization", "cookie", "credential", "dsn", "connectionstring", "signature", "otp", "passcode", "bearer", "session",
	"csrf", "jwt", "hmac", "signing", "dqkey", "webhook"}

// omitKeys name customer content; a key that contains one never reveals its value.
var omitKeys = []string{"payload", "body", "rawbody", "content", "richtext", "customertext", "searchquery"}

// omitExact are generic customer-text field names matched in full (a contains match would catch hostname or queue_name).
var omitExact = map[string]bool{"title": true, "subject": true, "text": true, "description": true, "comment": true, "query": true,
	"q": true, "search": true, "summary": true, "html": true, "markdown": true, "note": true, "message": true, "reply": true,
	"prompt": true, "snippet": true, "name": true, "firstname": true, "lastname": true, "fullname": true, "displayname": true,
	"phone": true, "address": true, "headers": true, "header": true, "params": true, "form": true, "cookies": true, "data": true}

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

func isOmitKey(k string) bool { return omitExact[normKey(k)] || keyHas(k, omitKeys) }

// errSummary is the only text logged for an error: its Go type and, when it exposes Code(), the code. Foreign error text is never kept.
func errSummary(err error) (s string) {
	defer func() {
		if recover() != nil {
			s = redacted
		}
	}()
	s = fmt.Sprintf("%T", err)
	var c interface{ Code() string }
	if errors.As(err, &c) {
		s += ":" + RedactString(c.Code())
	}
	return s
}

// redactField redacts v given the key it is stored under: secret keys and omitted keys never reveal the value.
func redactField(key string, v any, depth int) any {
	switch {
	case keyHas(key, secretKeys):
		return redacted
	case isOmitKey(key):
		return omitted
	case strings.Contains(normKey(key), "email"):
		if s, ok := v.(string); ok {
			return HashEmail(s)
		}
		return redacted
	}
	return redactValue(v, depth)
}

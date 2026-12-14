package obs

import (
	"log/slog"
	"regexp"
	"strings"
)

var reSafeKey = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

// reservedRoot are the fields only the logger itself may write at the top level; a caller attribute with one of these keys is renamed.
var reservedRoot = map[string]bool{"ts": true, "time": true, "level": true, "msg": true, "request_id": true, "trace_id": true,
	"workspace_id": true, "user_id": true, "actor_type": true, "member_type": true, "route": true, "chain_id": true, "chain_depth": true,
	"release": true, "stage": true, "cost": true}

// safeKeys are the fields whose string values are enums, identifiers or templates chosen by code; every other string value is omitted.
var safeKeys = map[string]bool{"op": true, "operation": true, "status": true, "queue": true, "job_id": true, "job_type": true,
	"event": true, "kind": true, "type": true, "code": true, "method": true, "reason": true, "outcome": true, "result": true,
	"attempt": true, "tier": true, "ring": true, "database": true, "component": true, "provider": true, "action": true,
	"resource": true, "entity": true, "route": true, "feature": true, "flag": true, "state": true, "err": true, "error": true,
	"panic": true, "http.route": true, "http.method": true, "db.system": true,
	// F27 I10 (12.2 fields): enum-like strings chosen by code, never customer text.
	"service": true, "handler": true, "tick": true, "tick_outcome": true}

var safeSuffixes = []string{"_id", "_ids", "_ms", "_seconds", "_count", "_bytes", "_code", "_type", "_kind", "_status"}

func valueAllowed(key string) bool {
	k := strings.ToLower(key)
	if isKeyIDField(k) {
		return true
	}
	if keyHas(k, secretKeys) || isOmitKey(k) {
		return false
	}
	if safeKeys[k] {
		return true
	}
	for _, s := range safeSuffixes {
		if strings.HasSuffix(k, s) {
			return true
		}
	}
	return false
}

// isKeyIDField is the F27 12.2 field api_key_id: the id of a key, never the key. It contains "apikey" so the secret-key rule would redact it;
// its string value still goes through RedactString (a dq_ key or any secret-looking text is redacted).
func isKeyIDField(k string) bool { return normKey(k) == "apikeyid" }

func sanitizeKey(k string) string {
	if reSafeKey.MatchString(k) && RedactString(k) == k {
		return k
	}
	return "unsafe_key"
}

// sanitizeAttr applies the fail-closed policy to a caller attribute: keys must be lower snake case, groups under sensitive names and
// values under sensitive or unlisted keys are omitted, errors become type/code, and reserved top-level keys are renamed.
func sanitizeAttr(a slog.Attr, root bool) []slog.Attr {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup && a.Key == "" {
		return sanitizeAttrs(v.Group(), root)
	}
	key := sanitizeKey(a.Key)
	if root && reservedRoot[key] {
		key = "attr_" + key
	}
	if v.Kind() == slog.KindGroup {
		if keyHas(a.Key, secretKeys) || isOmitKey(a.Key) {
			return []slog.Attr{slog.String(key, omitted)}
		}
		sub := sanitizeAttrs(v.Group(), false)
		if len(sub) == 0 {
			return nil
		}
		return []slog.Attr{{Key: key, Value: slog.GroupValue(sub...)}}
	}
	return []slog.Attr{{Key: key, Value: sanitizeValue(a.Key, v)}}
}

func sanitizeAttrs(as []slog.Attr, root bool) []slog.Attr {
	var out []slog.Attr
	for _, a := range as {
		out = append(out, sanitizeAttr(a, root)...)
	}
	return out
}

func sanitizeValue(key string, v slog.Value) slog.Value {
	if sv, ok := v.Any().(stackValue); ok && v.Kind() == slog.KindAny && key == FieldStack {
		return slog.StringValue(string(sv))
	}
	if err, ok := v.Any().(error); ok && v.Kind() == slog.KindAny {
		return slog.StringValue(errSummary(err))
	}
	if keyHas(key, secretKeys) && !isKeyIDField(key) {
		return slog.StringValue(redacted)
	}
	if strings.Contains(normKey(key), "email") {
		return slog.AnyValue(redactField(key, v.Any(), 0))
	}
	switch v.Kind() {
	case slog.KindInt64, slog.KindUint64, slog.KindFloat64, slog.KindBool, slog.KindDuration, slog.KindTime:
		return v
	}
	if !valueAllowed(key) {
		return slog.StringValue(omitted)
	}
	return slog.AnyValue(redactValue(v.Any(), 0))
}

func nestGroups(groups []string, at []slog.Attr) []slog.Attr {
	for i := len(groups) - 1; i >= 0 && len(at) > 0; i-- {
		at = []slog.Attr{{Key: groups[i], Value: slog.GroupValue(at...)}}
	}
	return at
}

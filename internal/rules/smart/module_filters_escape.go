package smart

import (
	"encoding/json"
	"strings"
	"time"
)

const hexDigits = "0123456789ABCDEF"

// runURLEncode percent-encodes everything except the RFC 3986 unreserved characters.
func runURLEncode(_ *state, v Value, _ *Filter) (Value, error) {
	if v.Kind == KMissing {
		return v, nil
	}
	var sb strings.Builder
	for _, c := range []byte(strings.ToValidUTF8(v.raw(), "\uFFFD")) {
		if isLetter(c) || isDigit(c) || c == '-' || c == '.' || c == '_' || c == '~' {
			sb.WriteByte(c)
			continue
		}
		sb.WriteByte('%')
		sb.WriteByte(hexDigits[c>>4])
		sb.WriteByte(hexDigits[c&15])
	}
	return derive(v, Str(sb.String())), nil
}

// escapeFilter escapes for one sink and marks the value so the final sink step does not escape it again.
func escapeFilter(sink Sink) runFn {
	return func(_ *state, v Value, _ *Filter) (Value, error) {
		if v.Kind == KMissing {
			return v, nil
		}
		if v.Kind == KString && v.escFor == sink {
			return v, nil
		}
		out := derive(v, Str(Escape(sink, v.raw())))
		out.escFor = sink
		return out, nil
	}
}

// runJSON renders the value as a JSON literal (a missing value is null). The literal is marked as escaped for the
// json sink, so `{"a": {{x | json}}}` stays valid JSON; for any other sink it is text and is escaped there.
func runJSON(_ *state, v Value, _ *Filter) (Value, error) {
	b, err := json.Marshal(toNative(v))
	if err != nil {
		return v, errAt(CodeLimit, 0, "value cannot be encoded as JSON")
	}
	out := derive(v, Str(string(b)))
	out.escFor = SinkJSON
	return out, nil
}

// toNative converts a validated value tree to encoding/json types.
func toNative(v Value) any {
	switch v.Kind {
	case KString, KUUID:
		return strings.ToValidUTF8(v.S, "\uFFFD")
	case KInt:
		return v.I
	case KFloat:
		if v.F != v.F || v.F > 1.7e308 || v.F < -1.7e308 {
			return nil
		}
		return v.F
	case KBool:
		return v.B
	case KTime:
		return v.T.UTC().Format(time.RFC3339)
	case KList:
		out := make([]any, len(v.L))
		for i, e := range v.L {
			out[i] = toNative(e)
		}
		return out
	case KObject:
		out := make(map[string]any, len(v.O))
		for k, e := range v.O {
			out[strings.ToValidUTF8(k, "\uFFFD")] = toNative(e)
		}
		return out
	}
	return nil
}

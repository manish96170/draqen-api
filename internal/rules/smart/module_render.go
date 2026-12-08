package smart

import "strings"

// render is the last step of an expression: the value becomes text for the sink. Strings are untrusted and are
// escaped unless an escape filter already did it for this sink; numbers, booleans, uuids and times cannot contain
// a special character and pass as they are.
func (s *state) render(v Value) string {
	switch v.Kind {
	case KMissing:
		s.warn(WarnMissing, "value is missing, rendered empty")
		return ""
	case KString:
		if v.escFor == s.sink {
			return v.S
		}
		return Escape(s.sink, v.S)
	case KList:
		parts := make([]string, len(v.L))
		for i, e := range v.L {
			parts[i] = s.renderElem(e)
		}
		return strings.Join(parts, ", ")
	case KObject:
		s.warn(WarnType, "an object cannot be rendered as text")
		return ""
	}
	return v.raw()
}

func (s *state) renderElem(e Value) string {
	if e.Kind == KMissing || e.Kind == KObject {
		return ""
	}
	return s.render(e)
}

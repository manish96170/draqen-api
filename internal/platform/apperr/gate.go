package apperr

// Gate builds the 422 gate_failed error; extensions.gate matches the GateFailed schema (missing is never null).
func Gate(g GateInfo) *Error {
	missing := make([]map[string]string, 0, len(g.Missing))
	for _, m := range g.Missing {
		missing = append(missing, map[string]string{"field": m.Field, "reason": m.Reason})
	}
	e := New(CodeGateFailed, "")
	if g.Message != "" {
		e.Message = g.Message
	}
	return e.ext("gate", map[string]any{"rule_id": g.RuleID.String(), "message": g.Message, "missing": missing})
}

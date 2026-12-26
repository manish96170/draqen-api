package filter

// ftsCmp compiles the filter's free-text node. The search service owns rich
// query parsing; here user text remains a bound websearch query argument.
func (m *emitter) ftsCmp(ref colRef, op string, operand any) (string, error) {
	s, ok := operand.(string)
	if !ok {
		return "", bad("a search string is expected")
	}
	pos := "i.search @@ websearch_to_tsquery('simple', " + m.b.Arg(s) + ")"
	if op == "contains" {
		return pos, nil
	}
	return "NOT (" + pos + ")", nil
}

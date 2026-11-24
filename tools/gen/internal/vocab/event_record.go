package vocab

func decodeEvent(file string, r Record) (Event, error) {
	vals := map[string]string{}
	for _, k := range append(append([]string{}, eventRequired...), "notify_rule", "consumers_other") {
		f, ok := r.Fields[k]
		if !ok {
			if k == "notify_rule" || k == "consumers_other" {
				continue
			}
			return Event{}, &ParseError{file, r.Line, "event record is missing column " + k}
		}
		if vals[k], ok = jsonString(f); !ok {
			return Event{}, &ParseError{file, f.Line, "column " + k + " is not a JSON string"}
		}
	}
	if vals["type"] == "" {
		return Event{}, &ParseError{file, r.Line, "empty event type"}
	}
	e := Event{Type: vals["type"], Section: vals["section"], Emitter: vals["emitter"], Webhook: vals["webhook"],
		NotifyRule: vals["notify_rule"], Idempotency: vals["idempotency"], Ordering: vals["ordering"], Store: vals["store"]}
	var ok bool
	if e.Visibility, e.Profile, e.VisNote, ok = DecodeVisibility(vals["visibility"]); !ok {
		return e, &ParseError{file, r.Fields["visibility"].Line, "column visibility has unknown value " + vals["visibility"]}
	}
	routing(&e, vals["consumers_other"])
	return e, nil
}

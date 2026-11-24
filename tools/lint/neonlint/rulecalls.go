package main

import "strings"

// calls looks at function calls anywhere in the statement: session advisory locks and set_config with an is_local that is not literally true.
func calls(ts []token) (out []issue) {
	for i, t := range ts {
		if !isIdent(t) || i+1 >= len(ts) || ts[i+1].text != "(" || ts[i+1].kind != tOther {
			continue
		}
		name := lname(t) // quoted lower-case names ("pg_advisory_lock") are the same built-ins; schema qualification precedes the name
		if strings.HasPrefix(name, "pg_") && strings.Contains(name, "advisory") && strings.Contains(name, "lock") && !strings.Contains(name, "xact") {
			out = append(out, issue{t.line, "session-level advisory lock (use pg_advisory_xact_lock)", false})
		}
		if name == "set_config" && !localTrue(args(ts[i+2:])) {
			out = append(out, issue{t.line, "set_config is_local is not literally true (a session-level setting survives into the next pooled client)", false})
		}
	}
	return out
}

// args splits the tokens up to the matching ")" at depth 0 on commas.
func args(ts []token) (out [][]token) {
	depth, cur := 0, []token{}
	for _, t := range ts {
		if t.kind == tOther {
			switch t.text {
			case "(":
				depth++
			case ")":
				if depth == 0 {
					return append(out, cur)
				}
				depth--
			case ",":
				if depth == 0 {
					out, cur = append(out, cur), nil
					continue
				}
			}
		}
		cur = append(cur, t)
	}
	return append(out, cur)
}

func localTrue(a [][]token) bool {
	if len(a) != 3 || len(a[2]) != 1 {
		return false
	}
	t := a[2][0]
	switch t.kind {
	case tWord:
		return t.text == "true"
	case tStr:
		v := strings.ToLower(strings.Trim(t.text, "'"))
		return v == "t" || v == "true" || v == "on" || v == "yes" || v == "1"
	}
	return false
}

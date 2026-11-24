package main

import "strings"

// calls looks at function calls anywhere in the statement: session advisory locks and set_config with an is_local that is not literally true.
func calls(ts []token) (out []issue) {
	for i, t := range ts {
		if t.kind != tWord {
			continue
		}
		if strings.HasPrefix(t.text, "pg_") && strings.Contains(t.text, "advisory") && strings.Contains(t.text, "lock") && !strings.Contains(t.text, "xact") {
			out = append(out, issue{t.line, "session-level advisory lock (use pg_advisory_xact_lock)", false})
		}
		if t.text == "set_config" && i+1 < len(ts) && ts[i+1].text == "(" && !localTrue(args(ts[i+2:])) {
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

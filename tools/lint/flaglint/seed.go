package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	insertRe = regexp.MustCompile(`(?is)insert\s+into\s+(?:\w+\.)?feature_flags\s*\(([^)]*)\)\s*values`)
	anyIns   = regexp.MustCompile(`(?i)insert\s+into\s+(?:\w+\.)?"?feature_flags\b`)
	updRe    = regexp.MustCompile(`(?i)\bupdate\s+(?:\w+\.)?"?feature_flags\b`)
	castRe   = regexp.MustCompile(`(?i)^cast\s*\((.*)\s+as\s+\w+\)$`)
)

// operationalOn are the default-on operational switches of F00 section 13; any other seed must be off.
var operationalOn = map[string]bool{
	"platform.ratelimit_enforce": true, "platform.request_validation": true,
	"platform.visibility_temp_join": true, "platform.relay_inproc_kick": true,
}

// truthy reports whether a SQL value expression is a PostgreSQL boolean true (true, t, yes, y, on, 1,
// quoted or cast).
func truthy(v string) bool {
	v = strings.TrimSpace(v)
	if m := castRe.FindStringSubmatch(v); m != nil {
		v = m[1]
	}
	if i := strings.Index(v, "::"); i >= 0 {
		v = v[:i]
	}
	v = strings.ToLower(strings.Trim(strings.TrimSpace(v), "'()"))
	switch v {
	case "true", "t", "yes", "y", "on", "1":
		return true
	}
	return false
}

var layouts = []string{time.RFC3339Nano, "2006-01-02 15:04:05Z07:00", "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}

func parseTime(s string) (time.Time, error) {
	var err error
	for _, l := range layouts {
		var t time.Time
		if t, err = time.Parse(l, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, err
}

// split cuts s at depth-0 commas outside quotes.
func split(s string) []string {
	var out []string
	depth, start, quote := 0, 0, false
	for i, c := range s {
		switch {
		case c == '\'':
			quote = !quote
		case quote:
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

// tuples returns the parenthesised groups that follow VALUES.
func tuples(s string) []string {
	var out []string
	for {
		s = strings.TrimLeft(s, " \t\r\n,")
		if !strings.HasPrefix(s, "(") {
			return out
		}
		depth, quote, end := 0, false, -1
		for i, c := range s {
			if c == '\'' {
				quote = !quote
			} else if !quote && c == '(' {
				depth++
			} else if !quote && c == ')' {
				if depth--; depth == 0 {
					end = i
					break
				}
			}
		}
		if end < 0 {
			return out
		}
		out, s = append(out, s[1:end]), s[end+1:]
	}
}

func checkSeed(root, rel string, now time.Time, keys map[string]bool) ([]finding, error) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(root, rel)))
	if err != nil {
		return nil, err
	}
	src := string(data)
	var out []finding
	bad := func(pos int, msg string) {
		out = append(out, finding{rel, "flag-seed", msg, strings.Count(src[:pos], "\n") + 1})
	}
	if n, m := len(anyIns.FindAllStringIndex(src, -1)), len(insertRe.FindAllStringIndex(src, -1)); n != m {
		bad(anyIns.FindStringIndex(src)[0], "unsupported feature_flags INSERT (need a column list and VALUES)")
	}
	for _, m := range updRe.FindAllStringIndex(src, -1) {
		bad(m[0], "UPDATE of feature_flags is not analysable; seed flags with INSERT ... VALUES")
	}
	for _, m := range insertRe.FindAllStringSubmatchIndex(src, -1) {
		cols := split(strings.ReplaceAll(strings.ToLower(src[m[2]:m[3]]), `"`, ""))
		for _, t := range tuples(src[m[1]:]) {
			vals := split(t)
			if len(vals) != len(cols) {
				bad(m[0], "column and value counts differ")
				continue
			}
			row := map[string]string{}
			for i, c := range cols {
				row[c] = vals[i]
			}
			key := strings.Trim(row["key"], "'")
			keys[key] = true
			if truthy(row["is_enabled"]) && !operationalOn[key] {
				out = append(out, finding{rel, "flag-default-on", "flag " + key + " is seeded enabled; new flags default off", strings.Count(src[:m[0]], "\n") + 1})
			}
			if ex := strings.Trim(row["expires_at"], "'"); row["expires_at"] != "" && !strings.EqualFold(ex, "null") {
				exp, err := parseTime(strings.SplitN(ex, "::", 2)[0])
				switch {
				case err != nil:
					bad(m[0], "flag "+key+": expires_at is not a parseable timestamp")
				case exp.Before(now):
					out = append(out, finding{rel, "flag-expired", "flag " + key + " expired on " + exp.Format("2006-01-02") + "; remove it in code and seed", strings.Count(src[:m[0]], "\n") + 1})
				}
			}
		}
	}
	return out, nil
}

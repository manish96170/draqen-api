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
	dateRe   = regexp.MustCompile(`'(\d{4}-\d{2}-\d{2})`)
)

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
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return nil, err
	}
	src := string(data)
	var out []finding
	for _, m := range insertRe.FindAllStringSubmatchIndex(src, -1) {
		cols := split(strings.ToLower(src[m[2]:m[3]]))
		line := strings.Count(src[:m[0]], "\n") + 1
		for _, t := range tuples(src[m[1]:]) {
			vals := split(t)
			if len(vals) != len(cols) {
				out = append(out, finding{rel, "flag-seed", "column and value counts differ", line})
				continue
			}
			row := map[string]string{}
			for i, c := range cols {
				row[c] = vals[i]
			}
			key := strings.Trim(row["key"], "'")
			keys[key] = true
			if strings.EqualFold(row["is_enabled"], "true") && !strings.HasPrefix(key, "platform.") {
				out = append(out, finding{rel, "flag-default-on", "flag " + key + " is seeded enabled; new flags default off", line})
			}
			if d := dateRe.FindStringSubmatch(row["expires_at"]); d != nil {
				if exp, err := time.Parse("2006-01-02", d[1]); err == nil && exp.Before(now) {
					out = append(out, finding{rel, "flag-expired", "flag " + key + " expired on " + d[1] + "; remove it in code and seed", line})
				}
			}
		}
	}
	return out, nil
}

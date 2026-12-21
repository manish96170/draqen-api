package customers

import (
	"regexp"
	"strconv"
	"strings"
)

// reserved are the slugs that collide with static paths under /customers (RULE-1); a generated or given slug that equals one gets a -1 suffix.
var reserved = map[string]bool{"groups": true, "health-config": true, "fx-rates": true, "display-settings": true, "import": true, "batch-upsert": true, "me": true}

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

// Slugify turns a name into the ASCII slug of RULE-1: runs of other characters become one hyphen; a name with no ASCII letter or digit gives "customer".
func Slugify(name string) string {
	var b strings.Builder
	dash := true
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > MaxSlugLen {
		s = strings.TrimRight(s[:MaxSlugLen], "-")
	}
	if s == "" {
		return "customer"
	}
	return s
}

// ValidSlug is the pattern of the column.
func ValidSlug(s string) bool { return slugRE.MatchString(s) }

func withSuffix(base string, n int) string {
	suf := "-" + strconv.Itoa(n)
	if len(base)+len(suf) > MaxSlugLen {
		base = strings.TrimRight(base[:MaxSlugLen-len(suf)], "-")
	}
	return base + suf
}

// slugCandidates is the base then base-2 ... base-N; a reserved base starts at base-1 (RULE-1).
func slugCandidates(base string, n int) []string {
	out := make([]string, 0, n)
	start := 1
	if !reserved[base] {
		out = append(out, base)
		start = 2
	}
	for i := start; len(out) < n; i++ {
		out = append(out, withSuffix(base, i))
	}
	return out
}

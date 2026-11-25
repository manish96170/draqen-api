package lintkit

import (
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

type row struct {
	lint, rel, site, id string
	limit               int
}

// Expired reports whether an `expires` date (YYYY-MM-DD, valid through its whole UTC day) is over at now.
func Expired(expires string, now time.Time) (bool, error) {
	t, err := time.Parse("2006-01-02", expires)
	if err != nil {
		return false, fmt.Errorf("expires %q must be YYYY-MM-DD", expires)
	}
	return !now.UTC().Before(t.AddDate(0, 0, 1)), nil
}

func parseRow(p []string, withLint bool, now time.Time) (r row, err error) {
	for i := range p {
		p[i] = strings.TrimSpace(p[i])
	}
	if withLint {
		if len(p) < 1 {
			return r, fmt.Errorf("row needs a lint column")
		}
		r.lint, p = p[0], p[1:]
	}
	want := []string{"reason", "owner", "findings", "expires"}
	shape := "path | reason: ... | owner: ... | findings: N | expires: YYYY-MM-DD"
	if withLint {
		want = append([]string{"site", "id"}, want...)
		shape = "lint | path | site: FUNC | id: FINDING | reason: ... | owner: ... | findings: N | expires: YYYY-MM-DD"
	}
	if len(p) != len(want)+1 || p[0] == "" || path.IsAbs(p[0]) || strings.Contains(p[0], "..") {
		return r, fmt.Errorf("row must be `%s` (every field is mandatory)", shape)
	}
	vals := map[string]string{}
	for _, kv := range p[1:] {
		k, v, ok := strings.Cut(kv, ":")
		v = strings.TrimSpace(v)
		if !ok || v == "" || vals[k] != "" || !slices.Contains(want, k) {
			return r, fmt.Errorf("field %q must be one of %v with a value", kv, want)
		}
		vals[k] = v
	}
	if len(vals) != len(want) {
		return r, fmt.Errorf("row must be `%s` (every field is mandatory)", shape)
	}
	exp, err := Expired(vals["expires"], now)
	if err != nil {
		return r, err
	}
	if exp {
		return r, fmt.Errorf("row for %s expired on %s: fix the code and remove it, or renew it with a new reason", p[0], vals["expires"])
	}
	r.limit, err = strconv.Atoi(vals["findings"])
	if err != nil || r.limit < 1 {
		return r, fmt.Errorf("row needs a positive findings count")
	}
	r.rel, r.site, r.id = p[0], vals["site"], vals["id"]
	return r, nil
}

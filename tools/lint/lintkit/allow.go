// Package lintkit holds the exception-list and import-resolution helpers shared by the CI lints.
package lintkit

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Lints are the names a row of lint.allow may carry in its first column: the lints that load and account for the list.
var Lints = map[string]bool{"authzlint": true, "rawsqllint": true, "clocklint": true}

type rowKey struct{ rel, site, id string }

type siteRow struct{ limit, used int }

// Allow is a parsed exception list. Rows of lint.allow are scoped to one finding id in one function of one file (Match);
// the rows of smallfiles.allow cap the findings of a whole file (Cap, Covers).
type Allow struct {
	Cap   map[string]int
	Rows  int
	hit   map[string]bool
	sites map[rowKey]*siteRow
}

// StaleRow is an approved finding that did not occur in the run.
type StaleRow struct{ Path, Site, ID string }

// Covers reports whether n findings in rel are all within an approved file-level exception (smallfiles.allow only).
func (a Allow) Covers(rel string, n int) bool {
	c, ok := a.Cap[rel]
	if ok && n > 0 && n <= c && a.hit != nil {
		a.hit[rel] = true
	}
	return ok && n <= c
}

// Stale lists the paths of file-level rows that hid no finding in the run.
func (a Allow) Stale() []string {
	var out []string
	for rel := range a.Cap {
		if !a.hit[rel] {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out
}

// Match reports whether one finding (file, enclosing function, finding id) is approved by a row. Each row hides at most
// its findings count; a finding with another site or id, or one over the count, is never covered.
func (a Allow) Match(rel, site, id string) bool {
	r := a.sites[rowKey{rel, site, id}]
	if r == nil {
		return false
	}
	r.used++
	return r.used <= r.limit
}

// StaleRows lists every approved finding that was not seen (all of its findings count must occur): remove or shrink the row.
func (a Allow) StaleRows() []StaleRow {
	var out []StaleRow
	for k, r := range a.sites {
		if r.used < r.limit {
			out = append(out, StaleRow{k.rel, k.site, k.id})
		}
	}
	sort.Slice(out, func(i, j int) bool { return fmt.Sprint(out[i]) < fmt.Sprint(out[j]) })
	return out
}

// LoadAllow reads rows against the UTC date of the clock package; see LoadAllowAt.
func LoadAllow(root, file, lint string) (Allow, error) {
	return LoadAllowAt(root, file, lint, clock.System().Now())
}

// LoadAllowAt reads lint.allow rows `lint | path | site: FUNC | id: FINDING | reason: ... | owner: ... | findings: N | expires: YYYY-MM-DD`
// or, when lint is "" (smallfiles.allow), `path | reason: ... | owner: ... | findings: N | expires: YYYY-MM-DD`. Every field is mandatory.
// A malformed row, an expired row, a duplicate, a missing path or an unknown lint is an error. A missing file is an empty list.
func LoadAllowAt(root, file, lint string, now time.Time) (Allow, error) {
	a := Allow{Cap: map[string]int{}, hit: map[string]bool{}, sites: map[rowKey]*siteRow{}}
	f, err := os.Open(filepath.Clean(filepath.Join(root, file)))
	if os.IsNotExist(err) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	defer func() { _ = f.Close() }()
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		r, err := parseRow(strings.Split(line, "|"), lint != "", now)
		if err != nil {
			return a, fmt.Errorf("%s:%d: %w", file, n, err)
		}
		if r.lint != "" && !Lints[r.lint] {
			return a, fmt.Errorf("%s:%d: unknown or unsupported lint %q", file, n, r.lint)
		}
		if _, err := os.Stat(filepath.Join(root, r.rel)); err != nil {
			return a, fmt.Errorf("%s:%d: path %s does not exist", file, n, r.rel)
		}
		key := r.lint + "|" + r.rel + "|" + r.site + "|" + r.id
		if seen[key] {
			return a, fmt.Errorf("%s:%d: duplicate row for %s", file, n, r.rel)
		}
		seen[key] = true
		a.Rows++
		if r.lint != lint {
			continue
		}
		if lint == "" {
			a.Cap[r.rel] = r.limit
		} else {
			a.sites[rowKey{r.rel, r.site, r.id}] = &siteRow{limit: r.limit}
		}
	}
	return a, sc.Err()
}

// CheckGrowth fails when the list holds more rows than the approved baseline in tools/lint/allow.baseline
// (lines `<list> <rows>`). A list without a baseline entry may hold no rows.
func CheckGrowth(root, list string, rows int) error {
	data, _ := os.ReadFile(filepath.Clean(filepath.Join(root, "tools/lint/allow.baseline")))
	base := 0
	for _, l := range strings.Split(string(data), "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[0] == list {
			base, _ = strconv.Atoi(f[1])
		}
	}
	if rows > base {
		return fmt.Errorf("%s has %d rows, approved baseline is %d (tools/lint/allow.baseline); the list must shrink", list, rows, base)
	}
	return nil
}

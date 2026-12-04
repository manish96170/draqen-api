package main

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

var durationRE = regexp.MustCompile(`^(\d{1,9})\s*(ms|s|min|h|d)?$`)

// badTimeout requires a positive finite lock_timeout or statement_timeout (ci-cd section 7). Zero is allowed only in a
// `-- +notx` file that declares `-- +long-running: reason`.
func badTimeout(t []sqlscan.Token, f migrate.File, long bool) string {
	j := skipWords(t, 1, "local", "session") + 1
	if j < len(t) && (t[j].Text == "=" || t[j].Is("to")) {
		j++
	}
	if j != len(t)-1 || (t[j].Kind != sqlscan.String && t[j].Kind != sqlscan.Number) {
		return "the timeout must be one literal value (not DEFAULT, an expression or a list)"
	}
	m := durationRE.FindStringSubmatch(strings.TrimSpace(t[j].Text))
	if m == nil {
		return "the timeout is not a duration literal"
	}
	if n, _ := strconv.Atoi(m[1]); n == 0 && (!f.NoTx || !long) {
		return "a zero (infinite) timeout needs a `-- +notx` file and `-- +long-running: reason`"
	}
	return ""
}

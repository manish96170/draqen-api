package main

import (
	"regexp"
	"strings"
)

var (
	lineComment  = regexp.MustCompile(`--[^\n]*`)
	blockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	space        = regexp.MustCompile(`\s+`)
	advisory     = regexp.MustCompile(`\bpg_(try_)?advisory_(un)?lock(_shared|_all)?\b`)
	sessionCfg   = regexp.MustCompile(`set_config\s*\([^;]*,\s*(false|'f'|'false'|0)\s*\)`)
	neonOnly     = regexp.MustCompile(`\bneon\s*\.|\bneon_[a-z_]+|extension\s+(if\s+not\s+exists\s+)?"?(neon|pg_session_jwt)\b|\bpg_session_jwt\b`)
)

// statements splits SQL text into lower-case, comment-free, whitespace-collapsed statements. A trailing space is kept so that a
// fragment such as "SET " (the head of a built statement) is still recognised.
func statements(s string) []string {
	s = blockComment.ReplaceAllString(lineComment.ReplaceAllString(s, ""), " ")
	var out []string
	for _, st := range strings.Split(s, ";") {
		st = space.ReplaceAllString(strings.ToLower(st), " ")
		if strings.TrimSpace(st) != "" {
			out = append(out, strings.TrimLeft(st, " "))
		}
	}
	return out
}

var setShape = regexp.MustCompile(`^set\s+(session\s|role\s|time\s+zone\b|[a-z_][a-z0-9_.]*\s*(=|\sto\s))`)

// sessionSet recognises SET statements by shape, so prose such as "set one or the other" in an error text is not a finding. A bare
// "SET " fragment (the head of a statement built at run time) is a finding.
func sessionSet(st string, fields []string) bool {
	if !strings.HasPrefix(st, "set ") {
		return false
	}
	if len(fields) > 1 && (fields[1] == "local" || fields[1] == "transaction" || fields[1] == "constraints") {
		return false
	}
	return len(fields) == 1 || setShape.MatchString(st)
}

// requestPathIssues names what in one statement breaks transaction pooling (neon pooler, rds-proxy, pgbouncer).
func requestPathIssues(st string) []string {
	var out []string
	fields := strings.Fields(st)
	switch {
	case sessionSet(st, fields):
		out = append(out, "session-level SET (use SET LOCAL or set_config(..., true) inside the transaction)")
	case strings.HasPrefix(st, "listen ") || st == "listen" || strings.HasPrefix(st, "unlisten"):
		out = append(out, "LISTEN/UNLISTEN needs a session (no transaction pooling)")
	case strings.HasPrefix(st, "prepare ") || strings.HasPrefix(st, "deallocate"):
		out = append(out, "named prepared statement (breaks transaction pooling)")
	case strings.HasPrefix(st, "discard"):
		out = append(out, "DISCARD touches session state")
	}
	if advisory.MatchString(st) {
		out = append(out, "session-level advisory lock (use pg_advisory_xact_lock)")
	}
	if sessionCfg.MatchString(st) {
		out = append(out, "set_config with is_local=false sets session state")
	}
	return out
}

type hit struct {
	line int
	msg  string
}

// mask blanks comments but keeps every offset and newline, so match positions map to source lines.
func mask(s string) string {
	blank := func(m string) string { return regexp.MustCompile(`[^\n]`).ReplaceAllString(m, " ") }
	return blockComment.ReplaceAllStringFunc(lineComment.ReplaceAllStringFunc(s, blank), blank)
}

// migrationIssues flags SQL that exists only on Neon, so a migration cannot run on rds, rds-proxy or plain postgres.
func migrationIssues(src string) []hit {
	m := strings.ToLower(mask(src))
	var out []hit
	for _, ix := range neonOnly.FindAllStringIndex(m, -1) {
		out = append(out, hit{1 + strings.Count(m[:ix[0]], "\n"), "Neon-only SQL in a migration (extension, schema or role specific to Neon)"})
	}
	return out
}

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	lineComment = regexp.MustCompile(`--[^\n]*`)
	rlsStmt     = regexp.MustCompile(`(?is)^\s*alter\s+table\s+(?:only\s+)?(?:if\s+exists\s+)?(?:public\.)?([a-z_][a-z0-9_]*)\s+enable\s+row\s+level\s+security\b`)
	grantStmt   = regexp.MustCompile(`(?is)^\s*grant\s+(.+?)\s+on\s+(?:table\s+)?(.+?)\s+to\s+(.+)$`)
	sysGrantee  = regexp.MustCompile(`(?i)\bdraqen_system\b`)
	notTable    = regexp.MustCompile(`(?i)^(function|procedure|routine|schema|sequence|all|database|domain|type|language|foreign|large|tablespace)\b`)
)

// tenantTables are the tables with row level security in db/migrations that draqen_system holds no grant on: the system role has nothing to
// do with them, so SQL naming one in system code is a bug (or a grant the role contract does not know). A table the system role is granted
// (jobs, outbox, consumer_inbox, ...) is governed by column grants and policies of the roles migration and is not reported.
// Limits: a grant through ALL TABLES IN SCHEMA, a DO block or a dynamic statement is not seen; a drop or rename is not followed.
func tenantTables(root string) (map[string]bool, error) {
	dir := filepath.Join(root, "db", "migrations")
	if _, err := os.Stat(dir); err != nil {
		return nil, errors.New("no db/migrations under -root: the tenant tables cannot be derived")
	}
	rls, granted := map[string]bool{}, map[string]bool{}
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".sql") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, p := range files {
		b, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			return nil, err
		}
		for _, st := range strings.Split(lineComment.ReplaceAllString(string(b), ""), ";") {
			if m := rlsStmt.FindStringSubmatch(st); m != nil {
				rls[strings.ToLower(m[1])] = true
			}
			noteGrant(st, granted)
		}
	}
	if len(rls) == 0 {
		return nil, fmt.Errorf("no ROW LEVEL SECURITY table found under %s", dir)
	}
	for t := range granted {
		delete(rls, t)
	}
	return rls, nil
}

func noteGrant(st string, granted map[string]bool) {
	m := grantStmt.FindStringSubmatch(st)
	if m == nil || notTable.MatchString(strings.TrimSpace(m[2])) || !sysGrantee.MatchString(m[3]) {
		return
	}
	if p := strings.ToLower(strings.TrimSpace(m[1])); strings.HasPrefix(p, "execute") || strings.HasPrefix(p, "usage") {
		return
	}
	for _, t := range strings.Split(m[2], ",") {
		granted[strings.TrimPrefix(strings.ToLower(strings.TrimSpace(t)), "public.")] = true
	}
}

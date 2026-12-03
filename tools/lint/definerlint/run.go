package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

type srcFile struct {
	Rel   string
	Stmts []sqlscan.Stmt // the Up section only; a Down section only undoes
}

// result carries the findings and the accounting that proves the lint looked at something.
type result struct {
	Findings                                  []finding
	Files, Stmts, Funcs, Definers, Partitions int
}

var dynDDL = regexp.MustCompile(`(?i)\b(create|alter)\s+(or\s+replace\s+)?(function|procedure|routine)\b|\bpartition\s+of\b|\battach\s+partition\b`)
var dynExec = regexp.MustCompile(`(?i)\bexecute\b`)

// dynamic reports code (a DO block, a function or a procedure) that issues function or partition DDL or runs dynamic SQL (EXECUTE): what a
// migration does by calling it cannot be read statically, so any such body is refused.
func dynamic(st sqlscan.Stmt) bool {
	t := st.Toks
	isDo := word(t, 0) == "do"
	code := isDo || word(t, 0) == "create" && (kindWord(word(t, 1)) || seq(t[:min(len(t), 4)], "or", "replace") && kindWord(word(t, 3)))
	for _, k := range t {
		if (k.Kind == sqlscan.Dollar || code && k.Kind == sqlscan.String) && (dynDDL.MatchString(k.Text) || code && dynExec.MatchString(k.Text)) {
			return true
		}
	}
	return false
}

// analyse walks the files in plan order. A statement it cannot read is an error (exit 2), never a pass.
func analyse(files []srcFile, complete bool) (result, error) {
	res := result{Files: len(files)}
	fns, tbl := newFnState(), newTblState()
	pathSet = false
	for _, f := range files {
		for _, st := range f.Stmts {
			res.Stmts++
			nameErr = ""
			if err := sessionPath(f.Rel, st); err != nil {
				return res, err
			}
			ok, err := fns.create(f.Rel, st)
			if err == nil && !ok {
				ok, err = fns.alter(f.Rel, st)
			}
			if err != nil {
				return res, err
			}
			if !ok && !fns.drop(st) {
				fns.grant(st)
			}
			if !ok && has(st.Toks, "definer") {
				return res, fmt.Errorf("%s:%d: the word DEFINER outside a CREATE or ALTER FUNCTION cannot be analysed", f.Rel, st.Line)
			}
			if dynamic(st) {
				res.Findings = append(res.Findings, finding{f.Rel, st.Line, "dynamic-ddl", "function or partition DDL inside a body cannot be checked; write it as a plain statement"})
			}
			tbl.feed(f.Rel, st)
			if nameErr != "" {
				return res, fmt.Errorf("%s:%d: %s", f.Rel, st.Line, nameErr)
			}
		}
	}
	var d []finding
	d, res.Definers = checkFns(fns, complete)
	res.Funcs, res.Partitions = fns.seen, len(tbl.parts)
	res.Findings = append(append(res.Findings, d...), checkParts(tbl)...)
	sort.SliceStable(res.Findings, func(i, j int) bool {
		a, b := res.Findings[i], res.Findings[j]
		return a.File < b.File || a.File == b.File && (a.Line < b.Line || a.Line == b.Line && a.Rule < b.Rule)
	})
	return res, nil
}

func (r result) summary() string {
	return fmt.Sprintf("definerlint: analysed %d files, %d statements, %d functions (%d SECURITY DEFINER), %d partitions; %d findings",
		r.Files, r.Stmts, r.Funcs, r.Definers, r.Partitions, len(r.Findings))
}

// incomplete is the accounting of a run that stopped on a tool error: how far it got, never a verdict.
func (r result) incomplete() string {
	return fmt.Sprintf("definerlint: INCOMPLETE (tool error, not a clean result): %d files loaded, %d statements read before the error", r.Files, r.Stmts)
}

func rules(fs []finding) string {
	var r []string
	for _, f := range fs {
		r = append(r, f.Rule)
	}
	sort.Strings(r)
	return strings.Join(r, ",")
}

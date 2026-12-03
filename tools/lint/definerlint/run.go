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

// dynamic reports a body (a function or DO block) that issues function or partition DDL: its result cannot be read statically.
func dynamic(st sqlscan.Stmt) bool {
	isDo := word(st.Toks, 0) == "do"
	for _, k := range st.Toks {
		if (k.Kind == sqlscan.Dollar || isDo && k.Kind == sqlscan.String) && dynDDL.MatchString(k.Text) {
			return true
		}
	}
	return false
}

// analyse walks the files in plan order. A statement it cannot read is an error (exit 2), never a pass.
func analyse(files []srcFile, complete bool) (result, error) {
	res := result{Files: len(files)}
	fns, tbl := newFnState(), newTblState()
	for _, f := range files {
		for _, st := range f.Stmts {
			res.Stmts++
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

func rules(fs []finding) string {
	var r []string
	for _, f := range fs {
		r = append(r, f.Rule)
	}
	sort.Strings(r)
	return strings.Join(r, ",")
}

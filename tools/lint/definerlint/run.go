package main

import (
	"fmt"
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
	Model                                     model
}

// analyse walks the files in plan order. A statement it cannot read is an error (exit 2), never a pass.
func analyse(files []srcFile, complete bool) (result, error) {
	res := result{Files: len(files)}
	fns, tbl := newFnState(), newTblState()
	pathSet = false
	for _, f := range files {
		fns.role = false
		for _, st := range f.Stmts {
			res.Stmts++
			nameErr = ""
			if err := checkForm(f.Rel, st); err != nil {
				return res, err
			}
			fd, err := checkBody(f.Rel, st)
			if err != nil {
				return res, err
			} else if fd != nil {
				res.Findings = append(res.Findings, *fd)
			}
			sessionPath(st)
			if isDefinerWindow(st.Src) {
				fns.role = true
			} else if isRoleReset(st.Src) {
				fns.role = false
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
			tbl.feed(f.Rel, st)
			if nameErr != "" {
				return res, fmt.Errorf("%s:%d: %s", f.Rel, st.Line, nameErr)
			}
		}
	}
	var d []finding
	d, res.Definers = checkFns(fns, complete)
	res.Funcs, res.Partitions, res.Model = fns.seen, len(tbl.parts), buildModel(fns, tbl)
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

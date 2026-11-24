// Command neonlint enforces ADR-011 / F00 U55: request-path code must work behind a transaction pooler (neon pooler, rds-proxy,
// pgbouncer) and migrations must not use Neon-only SQL. It flags, by resolved constant string value and by resolved pgx object:
// session-level SET (SET LOCAL and set_config(..., true) are fine), LISTEN, PREPARE/DEALLOCATE, pg_advisory_lock and its try/unlock
// forms (pg_advisory_xact_lock is fine), set_config whose is_local is not literally true, RESET, NOTIFY, LOAD, WITH HOLD cursors, temp
// tables without ON COMMIT DROP, ALTER ROLE/DATABASE ... SET, pgx Prepare/Deallocate/WaitForNotification, and in
// db/migrations/*.sql any neon extension, schema or neon_ identifier.
//
// SQL text is tokenized (comments, strings, quoted identifiers and dollar quotes respected) in Go constants, db/queries/**/*.sql (sqlc
// request SQL) and migrations. Dollar-quoted text is code only after DO/CREATE; a PL/pgSQL EXECUTE is followed (a constant string is
// analyzed, anything else is a finding). A sink is a method named Exec/Query/QueryRow/Queue... of pgx, database/sql or the platform db
// package (or a helper that passes its parameter to one, checked at its call sites). Its SQL argument must be a constant, a
// single-assignment constant, sqlb.Bind output, or a constant-headed "+" chain whose run-time operands are strconv integers,
// pgx.Identifier.Sanitize() or sqlb Builder.Arg; anything else, and using such a method as a value, is a finding. SQL that is not a
// well-formed known statement (shape check, not a parser) is a finding. Prose-like prefixes (LISTEN, LOAD, RESET, ...) count only
// where the text reaches a sink. Residual: a pgx Prepare reached through an unresolved interface. internal/platform/migrate, testkit, gen and cmd/dq are out of scope (owner connection, not requests).
//
// There is no allow-list: the tree has no findings and a finding is fixed, not listed. Usage: neonlint [-root DIR]. Output file:line: neon: message; exit 1 on findings, 2 on an internal error.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"sort"
)

type finding struct {
	File string
	Line int
	Msg  string
}

func (f finding) String() string { return fmt.Sprintf("%s:%d: neon: %s", f.File, f.Line, f.Msg) }

type run struct {
	root       string
	strict     bool
	wrap       map[*types.Func]int
	params     map[types.Object]bool
	single     map[types.Object]ast.Expr
	files, sql int
	out        []finding
}

func (r *run) add(file string, line int, msg string) {
	r.out = append(r.out, finding{file, line, msg})
}

// check scans root. strict (the CLI) refuses a vacuous scan: a missing source directory or no Go file at all is an error.
func check(root string, strict bool) (out []finding, err error) {
	defer func() {
		if p := recover(); p != nil {
			out, err = nil, fmt.Errorf("internal error, refusing to pass: %v", p)
		}
	}()
	r := &run{root: root, strict: strict, single: map[types.Object]ast.Expr{}}
	if err := r.goFiles(); err != nil {
		return nil, err
	}
	if err := r.sqlFiles("db/migrations", false); err != nil {
		return nil, err
	}
	if err := r.sqlFiles("db/queries", true); err != nil {
		return nil, err
	}
	if strict && r.files == 0 {
		return nil, fmt.Errorf("no Go file under %s/internal or cmd was scanned: wrong -root?", root)
	}
	out = r.out
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	out, err := check(*root, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "neonlint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}

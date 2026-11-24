// Command neonlint enforces ADR-011 / F00 U55: request-path code must work behind a transaction pooler (neon pooler, rds-proxy,
// pgbouncer) and migrations must not use Neon-only SQL. It flags, by resolved constant string value and by resolved pgx object:
// session-level SET (SET LOCAL and set_config(..., true) are fine), LISTEN, PREPARE/DEALLOCATE, pg_advisory_lock and its try/unlock
// forms (pg_advisory_xact_lock is fine), set_config with is_local=false, pgx Prepare/Deallocate/WaitForNotification, and in
// db/migrations/*.sql any neon extension, schema or neon_ identifier.
//
// Residuals (listed, not proven): SQL assembled at run time from non-constant parts, an is_local argument that is a variable, and a
// Prepare reached through an interface. internal/platform/migrate, testkit, gen and cmd/dq are out of scope (owner connection, not requests).
//
// There is no allow-list: the tree has no findings and a finding is fixed, not listed. Usage: neonlint [-root DIR]. Output file:line: neon: message; exit 1 on findings, 2 on an internal error.
package main

import (
	"flag"
	"fmt"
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
	root string
	out  []finding
}

func (r *run) add(file string, line int, msg string) {
	r.out = append(r.out, finding{file, line, msg})
}

func check(root string) (out []finding, err error) {
	defer func() {
		if p := recover(); p != nil {
			out, err = nil, fmt.Errorf("internal error, refusing to pass: %v", p)
		}
	}()
	r := &run{root: root}
	if err := r.goFiles(); err != nil {
		return nil, err
	}
	if err := r.migrations(); err != nil {
		return nil, err
	}
	out = r.out
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	out, err := check(*root)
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

// Command lockorderlint enforces the lock order of data-model/02 3.1 (DEC-2) from type information, not from names: inside one function or
// one call chain of the same transaction, nothing but inserts into history, outbox and change_log may follow the sync id allocation
// (syncid.NextSyncID or a SELECT of ops.next_sync_id). After it a statement of audit.write, config, status, team_counters, issue-row or
// epoch-bump class is a finding. The classes live in internal/platform/syncid/order.go (syncid.Classify).
//
// Recognition is by resolved objects and exact import paths: aliased, dot-imported, method-value, helper, closure, deferred and goroutine
// forms resolve; a same-named function in another package does not match. A statement is a call of Exec, Query, QueryRow, Queue or CopyFrom
// on a type of the module's db package, pgx or pgxpool; its SQL must be a constant. Rules:
//
//	after-sync       a classified statement or a call that reaches one, after the allocation
//	sql-unprovable   SQL that is not a constant, executed after the allocation
//	unprovable-call  a call through an interface or function value the tool cannot resolve, after the allocation
//	sync-alias       a call through an interface or function value with the signature of NextSyncID
//	func-value       NextSyncID or a statement method used as a value instead of a call, after the allocation for statements
//	goroutine        a goroutine that reaches a classified statement or the allocation
//	sync-caller      NextSyncID or SQL calling ops.next_sync_id outside events.Unit.Seal
//
// Residual (listed, not proven): a *pgx.Batch handed to a function value whose body is unknown, and one allocation per row in a loop
// (one id per chunk is a review rule). Branches merge conservatively; break and continue do not end a path. No exception list.
//
// Usage: lockorderlint [-root DIR]. Output file:line: lockorder: rule: message; exit 1 on findings, 2 on a tool error.
package main

import (
	"flag"
	"fmt"
	"os"
)

type finding struct {
	File string
	Line int
	Rule string
	Msg  string
}

func (f finding) String() string {
	return fmt.Sprintf("%s:%d: lockorder: %s: %s", f.File, f.Line, f.Rule, f.Msg)
}

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	out, err := run(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lockorderlint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}

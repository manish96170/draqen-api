// Command lockorderlint enforces the lock order of data-model/02 3.1 (DEC-2) from type information, not from names. Each function is walked
// with its callees, closures, interface implementers (every module type that implements the interface) and function values inlined in
// execution order; deferred calls run last-in, first-out on every exit path. The SQL of a statement is tokenized (comments, literals,
// quoted identifiers and qualification are read, not matched as text) and classified by syncid.Class: the ordered steps 1 to 8, the inserts
// into history, outbox and change_log that alone may follow step 8, consumer tables and user-private state.
//
// Rules:
//
//	after-sync          anything but a history, outbox or change_log insert after the sync id allocation (reads included)
//	lock-order          a step below one already reached, config with team_counters or issues, consumer with steps 3 to 8, private state with step 8
//	second-allocation   a second allocation on a path, including one per loop iteration
//	sql-unprovable      a statement kind the tool cannot classify, or non-constant SQL after the allocation
//	unprovable-call     an interface or function value it cannot resolve that receives an event unit (or, after the allocation, a transaction)
//	sync-alias          a call with the signature of NextSyncID through an interface or function value
//	func-value          NextSyncID, or after the allocation a statement method, used as a value
//	goroutine           a goroutine that reaches a statement or the allocation
//	sync-caller         NextSyncID or SQL calling ops.next_sync_id outside events.Unit.Seal
//
// Types load once: module packages from source, everything else from the export data of one `go list -deps -export` call (an error inside
// a module). Residual (listed, not proven): one transaction is assumed per function (a parameter may alias the unit's transaction, so it is
// not provably independent; db.WithTx closures are fresh), a *pgx.Batch given to a function value is not followed, non-constant SQL before
// the allocation is not classified, recursion is walked once, sorted multi-row locking is not checked.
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
	res, err := analyse(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lockorderlint:", err)
		os.Exit(2)
	}
	for _, f := range res.Findings {
		fmt.Println(f)
	}
	fmt.Fprintf(os.Stderr, "lockorderlint: analysed %d packages, %d files, %d functions in %d distinct build configurations; unanalysed %d (%d acknowledged in %s)\n",
		res.Packages, res.Files, res.Functions, res.Configs, res.Unanalysed, len(res.Acknowledged), allowFile)
	for _, u := range res.Acknowledged {
		fmt.Fprintf(os.Stderr, "lockorderlint: acknowledged %s %s: %s\n", u.Kind, u.Name, u.Why)
	}
	if len(res.Findings) > 0 {
		os.Exit(1)
	}
}

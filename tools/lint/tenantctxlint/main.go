// Command tenantctxlint enforces F00 16.1 rules 3 and 4 and multi-company-deployment.md section 9 from type information: no request or
// tenant data in package-level state, and no deployment-tier branching in modules. In non-test code under internal/ and cmd/ (not
// internal/gen) it flags:
//
//	pkg-var-tenant   a package-level variable whose type can hold request or tenant data (context, http request, uuid, reqctx and tenancy
//	                 types, sync.Pool, sync.Map, atomic.Value, any in a container) or whose name has a tenant word. A static literal table
//	                 or constant that nothing writes, an error value and a compiled regexp are immutable and pass.
//	tenant-write     a write to package-level state with tenant evidence in the variable, the written value or the statement.
//	pkg-var-written  any other write to package-level state that is not proved to run only at start-up. A write is an assignment, an
//	                 index or field write, delete, clear, copy, a pointer or reference passed to a mutating function, and a call or method
//	                 value of a method that mutates its receiver, also through a local alias or another package's variable. Start-up
//	                 code is init, main of a command and what only they call (typedkit.Startup); a function name proves nothing.
//	tier-branch      a comparison or switch on a deployment tier (tenancy.Tier, or the Tier of a Placement) outside internal/platform/db;
//	                 an admin role tier is not a deployment tier.
//
// Unparseable files are an error (exit 2). The only exception is typedkit.ReviewedStartup, a table whose rows need reason, owner and expiry.
//
// Usage: tenantctxlint [-root DIR]. Output file:line: tenantctx: rule: message; exit 1 on findings.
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
	return fmt.Sprintf("%s:%d: tenantctx: %s: %s", f.File, f.Line, f.Rule, f.Msg)
}

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	out, err := run(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tenantctxlint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}

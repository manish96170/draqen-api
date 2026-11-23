// Command tenantctxlint enforces F00 16.1 rules 3 and 4 and multi-company-deployment.md section 9: no request or tenant data in
// package-level state, and no tier branching in modules. In non-test code under internal/ and cmd/ (not internal/gen) it flags:
//
//	pkg-var-tenant   a package-level variable whose name or type is tenant-capable (workspace, tenant, actor, member, session,
//	                 credential, request, user ...; context, http request, reqctx, tenancy and uuid types; sync.Pool, sync.Map,
//	                 atomic.Value; any in a container). A static literal table that nothing writes is a lookup table and passes.
//	tenant-write     a write (assignment, index or field write, delete, clear, mutating method such as Store or Put, address
//	                 passed to a call, also through a local alias or another package's exported variable) to package-level
//	                 state in a statement or function that carries tenant or request evidence. Includes init().
//	pkg-var-written  any other write to package-level state outside init and the start-up functions (Register*, Configure*,
//	                 Set*, Init*, Setup*, Install*, Reset*, Shutdown*, Close*).
//	tier-branch      a comparison or switch on a tier outside internal/platform/db.
//
// Error values (errors.New, fmt.Errorf, Err* composite errors) and compiled regexps are immutable and pass. Unparseable files are
// an error (exit 2). There is no exception list: the allow baseline stays untouched.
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

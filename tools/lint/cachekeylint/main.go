// Command cachekeylint enforces the cache boundary of F00 16.2 and multi-company-deployment.md section 4.1 row 9: a key handed to a
// cache must be built by tenantcache.Key or tenantcache.MustKey. A cache is a receiver, field, variable or type whose name contains
// "cache". It rejects literals, constants, concatenation, fmt.Sprintf and other computed keys, a key held in a variable that is not
// built by Key on every path, a parameter that is not refused through tenantcache.Guard, Key calls that are error keys by
// construction (uuid.Nil workspace, empty kind) and a cache call inside the branch where tenantcache.IsErrorKey is true.
// Unparseable files are an error (exit 2). There is no exception list: the allow baseline stays untouched.
//
// Usage: cachekeylint [-root DIR]. Output file:line: cachekey: rule: message; exit 1 on findings.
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
	return fmt.Sprintf("%s:%d: cachekey: %s: %s", f.File, f.Line, f.Rule, f.Msg)
}

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	out, err := run(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cachekeylint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}

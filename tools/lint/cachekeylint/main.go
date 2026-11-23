// Command cachekeylint enforces the cache boundary of F00 16.2 and multi-company-deployment.md section 4.1 row 9, from type
// information, not from names. Every key that reaches a cache access must be a string built by tenantcache.Key or MustKey (the
// module's own package, by exact import path) and an error key must be refused before the access.
//
// A cache access is any of: an index, delete or map-literal key of a map held in a package variable or struct field that the program
// mutates; a method call or method value of a type with both a read verb and a write verb (Get/Set, Load/Store ... including sync.Map,
// generics, interfaces and promoted methods). Rules: key-not-tenantcache (literal, constant, concatenation, Sprintf, helper, field),
// key-unrefused (a Key result used without a dominating tenantcache.Guard or IsErrorKey refusal on every path), key-origin (a parameter
// whose callers do not all pass a tenantcache key), key-not-string (struct, array or other keys), error-key (nil workspace, empty kind,
// access inside the error branch), cache-method-value (a cache method taken as a value). Keys read back from the map's own keys are
// accepted, values are not. A file that does not parse is an error (exit 2). No exception list.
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

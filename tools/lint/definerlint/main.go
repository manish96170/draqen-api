// Command definerlint guards the SECURITY DEFINER inventory and the partition contract of db/migrations (F00-U59; data-model/01 3.0.3 and 4.5).
//
// Rules (output `file:line: rule: message`): inventory (a definer function must be a row of the inventory, by exact signature once shipped),
// search-path (SET search_path starting with pg_catalog, no public, pg_temp last), public-execute (end state executable by PUBLIC: it
// judges the final state across files, while migrationlint refuses each GRANT TO PUBLIC statement), grantee (EXECUTE only to the roles of
// the row, and at least one), owner (draqen_definer), volatility, workspace-arg (the workspace comes from the context, not an argument,
// except PRE and the two listed groups), moved (renamed or moved), dynamic-ddl (function or partition DDL inside a body), and for every
// partition: partition-rls (ENABLE and FORCE), partition-policy (none of its own) and partition-grants (exactly the parent's).
//
// Fails closed: a file or statement it cannot parse, an empty tree or a tree with no definer function is exit 2, and a run that finishes
// prints the counts of files, statements, functions, definers and partitions analysed, and a run that stops on an error prints the counts
// reached so far on stderr, marked INCOMPLETE. No pg_query_go (cgo): migrations are read with internal/platform/migrate/sqlscan.
//
// Usage: definerlint [-root DIR]. Exit 1 on findings, 2 on a tool error.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
)

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	res, err := lint(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "definerlint:", err)
		fmt.Fprintln(os.Stderr, res.incomplete())
		os.Exit(2)
	}
	for _, f := range res.Findings {
		fmt.Println(f)
	}
	fmt.Println(res.summary())
	if len(res.Findings) > 0 {
		os.Exit(1)
	}
}

func lint(root string) (result, error) {
	files, err := load(root)
	if err != nil {
		return result{}, err
	}
	if len(files) == 0 {
		return result{}, errors.New("no migration file found: refusing to report a clean tree it did not read")
	}
	res, err := analyse(files, true)
	if err != nil {
		return res, err
	}
	if res.Definers == 0 {
		return res, errors.New("no SECURITY DEFINER function found although the inventory ships some: the parser is blind or the tree is wrong")
	}
	return res, nil
}

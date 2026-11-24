// Command catsnap maintains catalogs-snapshot/, the vendored copy of the docs repo catalogues that the generators read.
//
//	catsnap sync -docs DIR   copy DIR/docs/catalogs into catalogs-snapshot/ and rewrite MANIFEST.json (run locally)
//	catsnap check            fail when MANIFEST.json and the files of catalogs-snapshot/ disagree (run in CI)
//
// check never contacts the docs repo, so CI does not fail when the docs repo moves ahead of the snapshot.
package main

import (
	"flag"
	"fmt"
	"os"
)

const dir = "catalogs-snapshot"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: catsnap sync -docs DIR | catsnap check")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "sync":
		fs := flag.NewFlagSet("sync", flag.ExitOnError)
		docs := fs.String("docs", "", "docs repo checkout (the directory holding docs/catalogs)")
		_ = fs.Parse(os.Args[2:])
		err = syncSnapshot(*docs)
	case "check":
		err = check()
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "catsnap:", err)
		os.Exit(1)
	}
}

// Command permcat generates internal/gen/permcat from permissions.merged.yaml.
//
//	go run ./tools/gen/permcat [-catalog docs/catalogs] [-out PATH] [-check]
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/manish96170/draqen-api/tools/gen/catverify"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("permcat", flag.ContinueOnError)
	catalog := fs.String("catalog", "docs/catalogs", "directory holding permissions.merged.yaml")
	out := fs.String("out", "internal/gen/permcat/atoms_gen.go", "generated Go file")
	check := fs.Bool("check", false, "fail when the generated file is missing or stale")
	noVerify := fs.Bool("no-verify", false, "trust the merged YAML without re-running catalogs/tools/merge.py")
	if err := fs.Parse(args); err != nil {
		return err
	}
	file := filepath.Join(*catalog, "permissions.merged.yaml")
	if !*noVerify {
		if err := catverify.Merged(*catalog, "permissions.merged.yaml"); err != nil {
			return err
		}
	}
	src, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		return fmt.Errorf("read catalogue: %w (pass -catalog)", err)
	}
	cat, err := parse(file, src)
	if err != nil {
		return err
	}
	data, err := emit(cat)
	if err != nil {
		return err
	}
	cdata, err := emitCatalog(file, cat)
	if err != nil {
		return err
	}
	if filepath.Base(*out) == catalogFile {
		return fmt.Errorf("-out %s collides with the generated catalog file %s; name the atoms file differently", *out, catalogFile)
	}
	if err := writeOrCheck(*out, data, *check); err != nil {
		return err
	}
	if err := writeOrCheck(filepath.Join(filepath.Dir(*out), catalogFile), cdata, *check); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "permcat: %d atoms, %d entitlement keys\n", len(cat.Atoms), len(cat.Entitlements))
	return nil
}

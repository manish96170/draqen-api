package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("registries", flag.ContinueOnError)
	root := fs.String("root", ".", "repository root holding internal/<module>/registry")
	catalog := fs.String("catalog", "docs/catalogs", "directory holding the merged permission and event catalogues")
	out := fs.String("out", "internal/gen/registries_gen.go", "generated Go file")
	check := fs.Bool("check", false, "fail when the generated file is missing or stale")
	noVerify := fs.Bool("no-verify", false, "trust the merged YAML without re-running catalogs/tools/merge.py")
	if err := fs.Parse(args); err != nil {
		return err
	}
	v, err := loadVocab(*catalog, !*noVerify)
	if err != nil {
		return err
	}
	reg, errs := load(*root, v)
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	data, err := emit(reg)
	if err != nil {
		return err
	}
	if err := writeOrCheck(*out, data, *check); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "registries: %d modules, %d permissions, %d settings, %d event declarations\n",
		reg.Modules, len(reg.Permissions), len(reg.Settings), len(reg.Events))
	return nil
}

func writeOrCheck(path string, data []byte, check bool) error {
	if !check {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0o600)
	}
	cur, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return fmt.Errorf("drift: %s is missing; run `go run ./tools/gen/registries`", path)
	}
	if string(cur) != string(data) {
		return fmt.Errorf("drift: %s is stale; run `go run ./tools/gen/registries`", path)
	}
	return nil
}

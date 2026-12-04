// Command eventcat generates internal/gen/eventcat from events.merged.yaml.
//
//	go run ./tools/gen/eventcat [-catalog docs/catalogs] [-out PATH] [-check]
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
	fs := flag.NewFlagSet("eventcat", flag.ContinueOnError)
	catalog := fs.String("catalog", "docs/catalogs", "directory holding events.merged.yaml")
	out := fs.String("out", "internal/gen/eventcat/events_gen.go", "generated Go file")
	check := fs.Bool("check", false, "fail when the generated file is missing or stale")
	noVerify := fs.Bool("no-verify", false, "trust the merged YAML without re-running catalogs/tools/merge.py")
	if err := fs.Parse(args); err != nil {
		return err
	}
	file := filepath.Join(*catalog, "events.merged.yaml")
	if !*noVerify {
		if err := catverify.Merged(*catalog, "events.merged.yaml"); err != nil {
			return err
		}
	}
	src, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		return fmt.Errorf("read catalogue: %w (pass -catalog)", err)
	}
	events, err := parseEvents(file, src)
	if err != nil {
		return err
	}
	data, err := emit(events)
	if err != nil {
		return err
	}
	if err := writeOrCheck(*out, data, *check); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "eventcat: %d events\n", len(events))
	return nil
}

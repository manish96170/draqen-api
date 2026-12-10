// Command dbshard splits the packages of the dbtest job into shards (platform-checks, make test-db).
//
// Usage: dbshard -n N -i I     prints the packages of shard I (0-based) of N, one import path per line
//
//	dbshard -n N -check  fails unless every package is in exactly one of the N shards and no shard is empty
//
// The package list is `go list -tags dbtest,eventcat ./...`, so a new package joins a shard with no edit. weights.txt only
// balances the shards (see assign.go).
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	n := flag.Int("n", 0, "number of shards")
	i := flag.Int("i", -1, "shard index, 0-based")
	check := flag.Bool("check", false, "verify the partition instead of printing a shard")
	weightsPath := flag.String("weights", "tools/dbshard/weights.txt", "weights file")
	flag.Parse()
	if err := run(*n, *i, *check, *weightsPath); err != nil {
		fmt.Fprintln(os.Stderr, "dbshard:", err)
		os.Exit(1)
	}
}

func run(n, i int, check bool, weightsPath string) error {
	if n < 1 || (!check && (i < 0 || i >= n)) {
		return fmt.Errorf("need -n >= 1 and 0 <= -i < n (got n=%d i=%d)", n, i)
	}
	pkgs, module, err := listPackages()
	if err != nil {
		return err
	}
	rel := make([]string, len(pkgs))
	for k, p := range pkgs {
		rel[k] = strings.TrimPrefix(strings.TrimPrefix(p, module), "/")
	}
	weights, err := LoadWeights(weightsPath)
	if err != nil {
		return err
	}
	shards := Assign(rel, weights, n)
	if check {
		return Verify(rel, shards)
	}
	for _, p := range shards[i] {
		fmt.Println(toImport(module, p))
	}
	return nil
}

func toImport(module, rel string) string {
	if rel == "" {
		return module
	}
	return module + "/" + rel
}

func listPackages() ([]string, string, error) {
	mod, err := exec.Command("go", "list", "-m").Output()
	if err != nil {
		return nil, "", fmt.Errorf("go list -m: %w", err)
	}
	out, err := exec.Command("go", "list", "-tags", "dbtest,eventcat", "./...").Output()
	if err != nil {
		return nil, "", fmt.Errorf("go list: %w", err)
	}
	return strings.Fields(string(out)), strings.TrimSpace(string(mod)), nil
}

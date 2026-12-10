// Command dbshard splits the packages of the dbtest job into shards (platform-checks, make test-db).
//
// Usage: dbshard -n N -i I     prints the packages of shard I (0-based) of N, one import path per line
//
//	dbshard -n N -check  fails unless every package is in exactly one of the N shards and no shard is empty
//
// Output lines: an import path, or an import path, a tab and a -run regex for one part of a package split by test (split.txt).
// The package list is `go list -tags dbtest,eventcat ./...`, so a new package joins a shard with no edit. weights.txt only
// balances the shards (see assign.go).
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

func main() {
	n := flag.Int("n", 0, "number of shards")
	i := flag.Int("i", -1, "shard index, 0-based")
	check := flag.Bool("check", false, "verify the partition instead of printing a shard")
	dir := flag.String("dir", "tools/dbshard", "directory of weights.txt and split.txt")
	flag.Parse()
	if err := run(*n, *i, *check, *dir); err != nil {
		fmt.Fprintln(os.Stderr, "dbshard:", err)
		os.Exit(1)
	}
}

func run(n, i int, check bool, dir string) error {
	if n < 1 || (!check && (i < 0 || i >= n)) {
		return fmt.Errorf("need -n >= 1 and 0 <= -i < n (got n=%d i=%d)", n, i)
	}
	pkgs, module, err := listPackages()
	if err != nil {
		return err
	}
	weights, err := LoadWeights(dir + "/weights.txt")
	if err != nil {
		return err
	}
	splits, err := LoadSplits(dir + "/split.txt")
	if err != nil {
		return err
	}
	rel := make([]string, len(pkgs))
	for k, p := range pkgs {
		rel[k] = strings.TrimPrefix(strings.TrimPrefix(p, module), "/")
	}
	units, err := Units(rel, splits)
	if err != nil {
		return err
	}
	shards := Assign(units, unitWeight(weights, splits), n)
	if check {
		for pkg, parts := range splits {
			tests, err := ListTests(toImport(module, pkg))
			if err != nil {
				return err
			}
			if _, err := SplitTests(tests, parts); err != nil {
				return fmt.Errorf("%s: %w", pkg, err)
			}
		}
		return Verify(units, shards)
	}
	for _, u := range shards[i] {
		line, err := render(module, u, splits)
		if err != nil {
			return err
		}
		fmt.Println(line)
	}
	return nil
}

// render prints a unit: the import path, plus a tab and a -run regex for a part of a split package.
func render(module, u string, splits map[string]int) (string, error) {
	pkg, k, isPart := strings.Cut(u, "#")
	imp := toImport(module, pkg)
	if !isPart {
		return imp, nil
	}
	part, _ := strconv.Atoi(k)
	tests, err := ListTests(imp)
	if err != nil {
		return "", err
	}
	byPart, err := SplitTests(tests, splits[pkg])
	if err != nil {
		return "", fmt.Errorf("%s: %w", pkg, err)
	}
	return imp + "\t" + RunRegex(byPart[part]), nil
}

// Units lists the packages, with a split package replaced by its parts; a split row naming no package is an error.
func Units(pkgs []string, splits map[string]int) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, p := range pkgs {
		parts, ok := splits[p]
		if !ok {
			out = append(out, p)
			continue
		}
		seen[p] = true
		for k := 0; k < parts; k++ {
			out = append(out, fmt.Sprintf("%s#%d", p, k))
		}
	}
	for p := range splits {
		if !seen[p] {
			return nil, fmt.Errorf("split.txt names %s, which is not a package", p)
		}
	}
	return out, nil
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

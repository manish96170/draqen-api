package main

import "fmt"

// Verify fails unless every package is in exactly one shard, nothing else is, and no shard is empty (an empty shard is a
// job that verifies nothing).
func Verify(pkgs []string, shards [][]string) error {
	seen := map[string]int{}
	for i, s := range shards {
		if len(s) == 0 {
			return fmt.Errorf("shard %d is empty", i)
		}
		for _, p := range s {
			seen[p]++
		}
	}
	for _, p := range pkgs {
		if seen[p] != 1 {
			return fmt.Errorf("package %q is in %d shards, want 1", p, seen[p])
		}
		delete(seen, p)
	}
	for p := range seen {
		return fmt.Errorf("package %q is in a shard but not in the package list", p)
	}
	return nil
}

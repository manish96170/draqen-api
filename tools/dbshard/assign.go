package main

import (
	"sort"
	"strings"
)

// defaultWeight is the cost, in seconds, of a package with no row in weights.txt.
const defaultWeight = 1.0

// Assign splits pkgs into n shards: heaviest package first, each onto the lightest shard so far (ties go to the lowest
// index, equal weights are taken in name order). The result depends only on the package set, the weights and n, so every
// shard job computes the same partition, and a package missing from weights.txt still lands in exactly one shard.
func Assign(pkgs []string, weight func(string) float64, n int) [][]string {
	order := append([]string(nil), pkgs...)
	sort.Strings(order)
	sort.SliceStable(order, func(i, j int) bool { return weight(order[i]) > weight(order[j]) })
	shards := make([][]string, n)
	load := make([]float64, n)
	for _, p := range order {
		best := 0
		for i := 1; i < n; i++ {
			if load[i] < load[best] {
				best = i
			}
		}
		shards[best] = append(shards[best], p)
		load[best] += weight(p)
	}
	for _, s := range shards {
		sort.Strings(s)
	}
	return shards
}

// unitWeight is the weight of a unit: a package, or "package#k" for part k of a package that is split by test (see split.go),
// which carries its share of the package weight.
func unitWeight(weights map[string]float64, splits map[string]int) func(string) float64 {
	return func(u string) float64 {
		pkg, _, isPart := strings.Cut(u, "#")
		w, ok := weights[pkg]
		if !ok {
			w = defaultWeight
		}
		if isPart {
			w /= float64(splits[pkg])
		}
		return w
	}
}

package main

import "sort"

// defaultWeight is the cost, in seconds, of a package with no row in weights.txt.
const defaultWeight = 1.0

// Assign splits pkgs into n shards: heaviest package first, each onto the lightest shard so far (ties go to the lowest
// index, equal weights are taken in name order). The result depends only on the package set, the weights and n, so every
// shard job computes the same partition, and a package missing from weights.txt still lands in exactly one shard.
func Assign(pkgs []string, weights map[string]float64, n int) [][]string {
	order := append([]string(nil), pkgs...)
	sort.Strings(order)
	sort.SliceStable(order, func(i, j int) bool { return weight(weights, order[i]) > weight(weights, order[j]) })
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
		load[best] += weight(weights, p)
	}
	for _, s := range shards {
		sort.Strings(s)
	}
	return shards
}

func weight(weights map[string]float64, p string) float64 {
	if w, ok := weights[p]; ok {
		return w
	}
	return defaultWeight
}

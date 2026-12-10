package main

import (
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func names(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("pkg/p%03d", i)
	}
	return out
}

func TestEveryPackageInExactlyOneShard(t *testing.T) {
	w := map[string]float64{"pkg/p001": 1900, "pkg/p002": 1400, "pkg/p010": 200}
	for _, n := range []int{1, 2, 4, 7} {
		pkgs := names(40)
		if err := Verify(pkgs, Assign(pkgs, unitWeight(w, nil), n)); err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
	}
}

func TestNewPackageLandsInAShardWithoutAWeightRow(t *testing.T) {
	w := map[string]float64{"pkg/p001": 1900}
	pkgs := append(names(20), "pkg/brand-new")
	shards := Assign(pkgs, unitWeight(w, nil), 4)
	if err := Verify(pkgs, shards); err != nil {
		t.Fatal(err)
	}
}

func TestDeterministicAndOrderIndependent(t *testing.T) {
	w := map[string]float64{"pkg/p001": 50, "pkg/p002": 50, "pkg/p003": 7}
	a := names(25)
	b := append([]string(nil), a...)
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	if !reflect.DeepEqual(Assign(a, unitWeight(w, nil), 4), Assign(b, unitWeight(w, nil), 4)) {
		t.Fatal("partition depends on the input order")
	}
}

func TestHeavyPackagesAreSpread(t *testing.T) {
	w := map[string]float64{"pkg/p000": 1900, "pkg/p001": 1400}
	shards := Assign(names(30), unitWeight(w, nil), 4)
	for _, s := range shards {
		heavy := 0
		for _, p := range s {
			if p == "pkg/p000" || p == "pkg/p001" {
				heavy++
			}
		}
		if heavy > 1 {
			t.Fatalf("both heavy packages share a shard: %v", s)
		}
	}
}

func TestVerifyCatchesMistakes(t *testing.T) {
	pkgs := []string{"a", "b"}
	for name, shards := range map[string][][]string{
		"missing":    {{"a"}, {"x"}},
		"twice":      {{"a", "b"}, {"b"}},
		"empty":      {{"a", "b"}, {}},
		"not listed": {{"a", "b"}, {"c"}},
	} {
		if Verify(pkgs, shards) == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestRealWeightsFileParses(t *testing.T) {
	w, err := LoadWeights("weights.txt")
	if err != nil || len(w) == 0 {
		t.Fatalf("weights.txt: %v (%d rows)", err, len(w))
	}
}

func realCheck(t *testing.T, rel []string, w map[string]float64) error {
	splits, err := LoadSplits("split.txt")
	if err != nil {
		t.Fatal(err)
	}
	units, err := Units(rel, splits)
	if err != nil {
		t.Fatal(err)
	}
	return Verify(units, Assign(units, unitWeight(w, splits), 4))
}

func TestRealRepositoryPartitions(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list over the whole module")
	}
	out, err := exec.Command("go", "list", "-m").Output()
	if err != nil {
		t.Fatal(err)
	}
	module := strings.TrimSpace(string(out))
	list, err := exec.Command("go", "list", "-tags", "dbtest,eventcat", "../../...").Output()
	if err != nil {
		t.Fatal(err)
	}
	var rel []string
	for _, p := range strings.Fields(string(list)) {
		rel = append(rel, strings.TrimPrefix(strings.TrimPrefix(p, module), "/"))
	}
	w, err := LoadWeights("weights.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := realCheck(t, rel, w); err != nil {
		t.Fatal(err)
	}
}

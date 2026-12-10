package main

import (
	"regexp"
	"testing"
)

func TestEveryTestInExactlyOnePart(t *testing.T) {
	tests := []string{"TestA", "TestB", "TestC", "TestD", "TestE", "TestF", "TestG", "TestH", "TestI", "TestJ", "TestK", "TestL"}
	parts, err := SplitTests(tests, 3)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, p := range parts {
		for _, n := range p {
			seen[n]++
		}
	}
	for _, n := range tests {
		if seen[n] != 1 {
			t.Fatalf("%s is in %d parts", n, seen[n])
		}
	}
}

func TestEmptyPartIsAnError(t *testing.T) {
	if _, err := SplitTests([]string{"TestOnly"}, 3); err == nil {
		t.Fatal("want an error for a part without tests")
	}
}

func TestRunRegexMatchesExactly(t *testing.T) {
	re := regexp.MustCompile(RunRegex([]string{"TestA", "TestB"}))
	if !re.MatchString("TestA") || re.MatchString("TestAB") || re.MatchString("XTestA") {
		t.Fatal("regex is not exact")
	}
}

func TestSplitPartsCarryTheirShareOfTheWeight(t *testing.T) {
	w := unitWeight(map[string]float64{"p": 90}, map[string]int{"p": 3})
	if w("p#1") != 30 || w("other") != defaultWeight {
		t.Fatal("bad weights")
	}
}

func TestUnknownSplitRowFails(t *testing.T) {
	if _, err := Units([]string{"a"}, map[string]int{"gone": 2}); err == nil {
		t.Fatal("want an error")
	}
}

func TestRealSplitFileParses(t *testing.T) {
	if _, err := LoadSplits("split.txt"); err != nil {
		t.Fatal(err)
	}
}

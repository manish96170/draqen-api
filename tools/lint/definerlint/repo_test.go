package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

const repoRoot = "../../.."

func TestRepoClean(t *testing.T) {
	res, err := lint(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range res.Findings {
		t.Error(f)
	}
	t.Log(res.summary())
}

// The accounting must come from the run: every shipped definer function is seen, and so are the bootstrap partitions.
func TestAccountingCountsTheTree(t *testing.T) {
	res, err := lint(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	built := 0
	for _, e := range inventory {
		if e.Shipped {
			built++
		}
	}
	if res.Definers != built || res.Files < 10 || res.Funcs < res.Definers || res.Partitions < 81 || res.Stmts < 400 {
		t.Fatalf("accounting is off: %s (built inventory rows: %d)", res.summary(), built)
	}
	for _, want := range []string{"files", "statements", "functions", "SECURITY DEFINER", "partitions"} {
		if !strings.Contains(res.summary(), want) {
			t.Errorf("summary lacks %q: %s", want, res.summary())
		}
	}
}

// A shipped function that no migration defines is reported (the inventory and the tree must agree).
func TestInventoryMissingWhenAFileIsGone(t *testing.T) {
	files, err := load(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	var keep []srcFile
	for _, f := range files {
		if !strings.Contains(f.Rel, "limiter_relay_grants") && !strings.Contains(f.Rel, "consumer_inbox_window") {
			keep = append(keep, f)
		}
	}
	res, err := analyse(keep, true)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(rules(res.Findings), "inventory-missing"); n != 4 {
		t.Fatalf("want 4 inventory-missing findings, got %d: %v", n, res.Findings)
	}
}

var suiteKey = regexp.MustCompile(`(?m)^\t"([a-z_]+\.[a-z_]+\([^"]*\))":`)

// The security suite pins the same shipped functions (definerAllow); a function in one list and not the other fails here.
func TestInventoryMatchesSecuritySuite(t *testing.T) {
	b, err := os.ReadFile(repoRoot + "/internal/platform/testkit/security/inventory_test.go")
	if err != nil {
		t.Fatal(err)
	}
	block, _, _ := strings.Cut(strings.SplitN(string(b), "var definerAllow", 2)[1], "\n}\n")
	suite := map[string]bool{}
	for _, m := range suiteKey.FindAllStringSubmatch(block, -1) {
		suite[m[1]] = true
	}
	mine := map[string]bool{}
	for _, e := range inventory {
		if e.Shipped {
			mine[e.Sig] = true
		}
	}
	if len(suite) == 0 || keys(suite) != keys(mine) {
		t.Fatalf("inventory.go and the security suite disagree\nlint:  %s\nsuite: %s", keys(mine), keys(suite))
	}
}

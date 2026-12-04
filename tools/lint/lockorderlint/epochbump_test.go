package main

import (
	"os"
	"regexp"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
)

// F00-U66: the two shipped bump statements are classified as step 7 (epoch) by the lint, read from the source of internal/platform/authzepoch so a change of
// the SQL cannot drift from the class; an epoch bump after the sync id allocation is an order violation, and the two bumps in a row are not.
func TestShippedEpochBumpsAreStepSeven(t *testing.T) {
	src, err := os.ReadFile("../../../internal/platform/authzepoch/bump.go")
	if err != nil {
		t.Fatal(err)
	}
	sqls := regexp.MustCompile("(?s)const (?:rolesSQL|subjectsSQL) = `(.*?)`").FindAllStringSubmatch(string(src), -1)
	if len(sqls) != 2 {
		t.Fatalf("found %d bump statements, want 2", len(sqls))
	}
	for _, m := range sqls {
		in := classify(m[1])
		if in.unknown || len(in.classes) != 1 || in.classes[0] != syncid.ClassEpoch {
			t.Errorf("%q classified as %v (unknown %v), want [epoch-bump]", m[1], in.classes, in.unknown)
		}
	}
	if !syncid.Violates(syncid.ClassSync, syncid.ClassEpoch) || syncid.Violates(syncid.ClassEpoch, syncid.ClassEpoch) || !syncid.Violates(syncid.ClassEpoch, syncid.ClassDomain) {
		t.Error("order table: epoch after next_sync_id must violate, epoch after epoch must not, a domain row after an epoch bump must")
	}
}

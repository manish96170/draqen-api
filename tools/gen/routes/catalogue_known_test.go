package main

import (
	"strings"
	"testing"
	"time"
)

// knownUntil is when the allowlists below stop applying. Each row is a finding in a fragment owned by another lane (or a catalogue entry
// that does not exist yet); the owner fixes the fragment or the catalogue and deletes the row.
// TODO(owner: lane A decisions): resolve every row, then remove this file.
const knownUntil = "2027-03-01"

// knownCostFindings are x-cost problems, matched as a substring of the problem text.
var knownCostFindings = []string{
	"identity.yaml: GET /roles: x-cost.item_param",
	"identity.yaml: GET /issues/{issue_id}/shares: x-cost.item_param",
	"identity.yaml: GET /organizations: x-cost.item_param",
}

// knownCatalogueFindings are atoms or entitlement keys missing from the catalogue, matched as a substring of the finding text.
var knownCatalogueFindings = []string{
	`acceptInvitation: x-permissions atom "authenticated"`,
	`getCapabilities: x-permissions atom "authenticated"`,
	`getMyPermissions: x-permissions atom "authenticated"`,
}

func filterKnown(msgs []string) []string { return dropKnown(msgs, knownCostFindings) }

func dropKnown(msgs, known []string) []string {
	var out []string
	for _, m := range msgs {
		listed := false
		for _, k := range known {
			listed = listed || strings.Contains(m, k)
		}
		if !listed {
			out = append(out, m)
		}
	}
	return out
}

func TestKnownFindingsHaveNotExpired(t *testing.T) {
	end, err := time.Parse("2006-01-02", knownUntil)
	if err != nil {
		t.Fatal(err)
	}
	if time.Now().After(end) {
		t.Fatalf("the known-findings allowlists expired on %s: fix the findings and delete catalogue_known_test.go", knownUntil)
	}
}

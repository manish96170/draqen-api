package filter

import (
	"encoding/json"
	"testing"
)

// OWNER: F07 8.4.5 P1 vs grammar, see PR body.
// knownUnprintable lists valid ASTs (they pass Validate) that have no text form under the EBNF of F07 8.4.1-8.4.3 and the normal form
// of 4.7. TestQLKnownUnprintableStaysUnprintable fails when one becomes printable, which forces the removal of its row after the owner
// decision. The generator of the property test never produces these shapes, so any other unprintable valid AST fails that test.
var knownUnprintable = map[string]string{
	"empty in":                   `{"priority":{"in":[]}}`,
	"empty nin":                  `{"priority":{"nin":[]}}`,
	"one element in":             `{"priority":{"in":[1]}}`,
	"title contains":             `{"title":{"contains":"x"}}`,
	"title notContains":          `{"title":{"notContains":"x"}}`,
	"empty some":                 `{"assignee":{"some":{}}}`,
	"empty none":                 `{"assignee":{"none":{}}}`,
	"empty every":                `{"assignee":{"every":{}}}`,
	"empty state":                `{"state":{}}`,
	"empty relation object":      `{"assignee":{}}`,
	"comparator plus quantifier": `{"assignee":{"eq":"x","some":{"name":{"eq":"a"}}}}`,
	"direct eq on relation":      `{"state":{"eq":"x"}}`,
	"direct in on relation":      `{"state":{"in":["a","b"]}}`,
	"comparator plus empty some": `{"assignee":{"eq":"x","some":{}}}`,
	"direct neq on relation":     `{"state":{"neq":"x"}}`,
	"direct nin on relation":     `{"state":{"nin":["x","y"]}}`,
	"direct nin one on relation": `{"state":{"nin":["x"]}}`,
	"direct in on to-many":       `{"assignee":{"in":["a","b"]}}`,
}

func TestQLKnownUnprintableStaysUnprintable(t *testing.T) {
	for name, j := range knownUnprintable {
		var a AST
		if err := json.Unmarshal([]byte(j), &a); err != nil {
			t.Fatal(err)
		}
		if _, probs := Validate(Ctx{MemberType: "internal"}, EntityIssue, a); len(probs) > 0 {
			t.Errorf("%s: no longer a valid AST (%v): remove the row", name, probs)
			continue
		}
		if text, err := Print(EntityIssue, a, PrintOpts{}); err == nil {
			t.Errorf("%s: now printable as %q: remove it from knownUnprintable", name, text)
		}
	}
}

package gates_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
)

func selected(t *testing.T, ch *gates.Change, exact, wild *gates.EdgeGates) []uuid.UUID {
	t.Helper()
	reg := gates.Launch(gates.Deps{})
	got, err := gates.Select(bg, reg, fakeMatcher{}, ch, exact, wild)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]uuid.UUID, len(got))
	for i, g := range got {
		out[i] = g.ID
	}
	return out
}

func same(a, b []uuid.UUID) bool { return slices.Equal(a, b) }

// F06-RULE-16: exact edge plus wildcard edge, enabled gates only, ordered by position then id, when_filter via the matcher, disabled edges
// contribute none.
func TestRule16Selection(t *testing.T) {
	off := gate("off", "comment_required", commentCfg, 0)
	off.Enabled = false
	when := func(tag, filter string, pos int) gates.Gate {
		g := gate(tag, "comment_required", commentCfg, pos)
		g.WhenFilter = json.RawMessage(filter)
		return g
	}
	disabled := &gates.EdgeGates{Enabled: false, Gates: []gates.Gate{gate("d", "comment_required", commentCfg, 0)}}
	cases := map[string]struct {
		exact, wild *gates.EdgeGates
		want        []uuid.UUID
	}{
		"exact and wildcard merged by position": {edge(gate("e2", "comment_required", commentCfg, 2)), edge(gate("w1", "comment_required", commentCfg, 1)), []uuid.UUID{id("w1"), id("e2")}},
		"equal positions order by id": {edge(gate("b", "comment_required", commentCfg, 1), gate("a", "comment_required", commentCfg, 1)), nil,
			sortedIDs("a", "b")},
		"disabled gate skipped":  {edge(off, gate("on", "comment_required", commentCfg, 1)), nil, []uuid.UUID{id("on")}},
		"disabled exact edge":    {disabled, edge(gate("w", "comment_required", commentCfg, 0)), []uuid.UUID{id("w")}},
		"disabled wildcard edge": {nil, disabled, nil},
		"when_filter true":       {edge(when("t", "true", 0)), nil, []uuid.UUID{id("t")}},
		"when_filter false":      {edge(when("f", "false", 0)), nil, nil},
		"no edges":               {nil, nil, nil},
		"unknown type is kept":   {edge(gate("u", "approval", `{}`, 0)), nil, []uuid.UUID{id("u")}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := selected(t, change(), tc.exact, tc.wild); !same(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func sortedIDs(tags ...string) []uuid.UUID {
	out := make([]uuid.UUID, len(tags))
	for i, t := range tags {
		out[i] = id(t)
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return out
}

// comment_required and pr_merged apply on transitions only (gate_types.applicable_on); a create selects none of them.
func TestSelectionOnCreateSkipsTransitionOnlyTypes(t *testing.T) {
	ch := change()
	ch.Create, ch.From = true, nil
	if got := selected(t, ch, nil, edge(gate("c", "comment_required", commentCfg, 0))); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

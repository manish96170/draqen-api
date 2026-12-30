// kb:authoring

package article

import "github.com/manish96170/draqen-api/internal/richtext"

// toKbDiff maps the block diff of richtext (equal, insert, delete, replace; indexes -1 where a side lacks the block) to the changes of the
// contract KbDiff: equal rows are dropped, insert is added (index in "to"), delete is removed (index in "from"), replace is changed (index in
// "to"). Order is the document order of the diff. Pure and deterministic.
func toKbDiff(d richtext.BlockDiff) []DiffChange {
	out := make([]DiffChange, 0, d.Stats.Added+d.Stats.Removed+d.Stats.Changed)
	for _, b := range d.Blocks {
		switch b.Op {
		case "insert":
			out = append(out, DiffChange{Op: "added", BlockIndex: b.BIndex, After: b.NodeB})
		case "delete":
			out = append(out, DiffChange{Op: "removed", BlockIndex: b.AIndex, Before: b.NodeA})
		case "replace":
			out = append(out, DiffChange{Op: "changed", BlockIndex: b.BIndex, Before: b.NodeA, After: b.NodeB})
		}
	}
	return out
}

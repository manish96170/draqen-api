package fieldcfg

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/google/uuid"
)

// Change is one row of a Plan.
type Change struct {
	ID      uuid.UUID
	Version int // stored version of an updated row
	Old     *Row
	New     *Row
}

// Plan is the difference between the live rows and a document: what a publish writes (F06 8.7).
type Plan struct {
	Insert []Change
	Update []Change
	Delete []Change
}

// Empty reports a plan that changes nothing.
func (p Plan) Empty() bool { return len(p.Insert)+len(p.Update)+len(p.Delete) == 0 }

func sameRow(a, b *Row) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// Diff computes the plan from live to next. Empty rows of next are ignored (a row with all attributes null is dropped at publish). newID makes
// the ids of inserted rows. The order is deterministic.
func Diff(live []LiveRow, next Doc, newID func() uuid.UUID) Plan {
	have := map[string]*LiveRow{}
	for i := range live {
		have[RowKey(&live[i].Row)] = &live[i]
	}
	var p Plan
	want := map[string]bool{}
	for i := range next.FieldConfigs {
		r := next.FieldConfigs[i]
		if IsEmptyRow(&r) {
			continue
		}
		k := RowKey(&r)
		want[k] = true
		l, ok := have[k]
		switch {
		case !ok:
			p.Insert = append(p.Insert, Change{ID: newID(), New: &r})
		case !sameRow(&l.Row, &r):
			old := l.Row
			p.Update = append(p.Update, Change{ID: l.ID, Version: l.Version, Old: &old, New: &r})
		}
	}
	for i := range live {
		if !want[RowKey(&live[i].Row)] {
			old := live[i].Row
			p.Delete = append(p.Delete, Change{ID: live[i].ID, Old: &old})
		}
	}
	for _, s := range [][]Change{p.Insert, p.Update, p.Delete} {
		slices.SortFunc(s, func(a, b Change) int { return cmpStr(changeKey(a), changeKey(b)) })
	}
	return p
}

func changeKey(c Change) string {
	if c.New != nil {
		return RowKey(c.New)
	}
	return RowKey(c.Old)
}

// LiveDoc is the snapshot document of the live rows.
func LiveDoc(live []LiveRow) Doc {
	d := Doc{V: DocV, FieldConfigs: make([]Row, 0, len(live)), Backfills: []json.RawMessage{}}
	for i := range live {
		d.FieldConfigs = append(d.FieldConfigs, live[i].Row)
	}
	return d
}

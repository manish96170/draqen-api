package fieldcfg_test

import (
	"math/rand"
	"reflect"
	"slices"
	"testing"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

func randRow(rnd *rand.Rand) fieldcfg.Row {
	r := rowAt(rnd.Intn(4))
	if rnd.Intn(2) == 0 {
		r.IsVisible = bp(rnd.Intn(2) == 0)
	}
	if rnd.Intn(2) == 0 {
		r.RequiredMode = sp([]string{"never", "on_create", "always"}[rnd.Intn(3)])
	}
	if rnd.Intn(3) == 0 {
		r.DefaultKind = sp([]string{"none", "current_user"}[rnd.Intn(2)])
	}
	if rnd.Intn(3) == 0 {
		r.SortKey = sp(string(rune('a' + rnd.Intn(5))))
	}
	if rnd.Intn(3) == 0 {
		r.LabelI18n = map[string]string{[]string{"en", "es"}[rnd.Intn(2)]: string(rune('a' + rnd.Intn(5)))}
	}
	if rnd.Intn(3) == 0 {
		r.Placement = map[string]bool{[]string{"board_card", "create_form"}[rnd.Intn(2)]: rnd.Intn(2) == 0}
	}
	return r
}

// Properties the doc relies on: order independence across levels, idempotence of re-folding the result as a base, and the split
// (fold of lower layers as base, then upper layers) equal to the whole fold.
func TestFoldProperties(t *testing.T) {
	rnd := rand.New(rand.NewSource(43))
	for i := 0; i < 500; i++ {
		rows := make([]fieldcfg.Row, 1+rnd.Intn(6))
		for j := range rows {
			rows[j] = randRow(rnd)
		}
		whole, src := fieldcfg.Fold(base(), rows)

		sorted := slices.Clone(rows)
		slices.SortStableFunc(sorted, func(a, b fieldcfg.Row) int { return a.Level() - b.Level() })
		shuffled := slices.Clone(sorted)
		for k := 0; k < 3; k++ {
			rnd.Shuffle(len(shuffled), func(a, b int) { shuffled[a], shuffled[b] = shuffled[b], shuffled[a] })
			slices.SortStableFunc(shuffled, func(a, b fieldcfg.Row) int { return a.Level() - b.Level() })
		}
		if got, _ := fieldcfg.Fold(base(), sorted); !reflect.DeepEqual(got, whole) {
			t.Fatalf("pre-sorted differs: %+v vs %+v", got, whole)
		}

		again, _ := fieldcfg.Fold(whole, rows)
		if !reflect.DeepEqual(again, whole) {
			t.Fatalf("not idempotent:\n%+v\n%+v", again, whole)
		}

		cut := rnd.Intn(len(sorted) + 1)
		low, lowSrc := fieldcfg.Fold(base(), sorted[:cut])
		split, splitSrc := fieldcfg.Fold(low, sorted[cut:])
		if !reflect.DeepEqual(split, whole) || !reflect.DeepEqual(fieldcfg.MergeSources(lowSrc, splitSrc), src) {
			t.Fatalf("split fold differs at %d", cut)
		}
	}
}

func BenchmarkFold(b *testing.B) {
	rnd := rand.New(rand.NewSource(1))
	rows := make([]fieldcfg.Row, 4)
	for i := range rows {
		rows[i] = randRow(rnd)
	}
	bs := base()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		fieldcfg.Fold(bs, rows)
	}
}

package filter

import (
	"math/rand"
	"sort"
	"testing"
)

type walkRow struct {
	null bool
	v    int
	id   int
}

func TestKeysetWalkProperties(t *testing.T) {
	for seed := int64(0); seed < 100; seed++ {
		r := rand.New(rand.NewSource(seed))
		rows := make([]walkRow, 100+r.Intn(200))
		for i := range rows {
			rows[i] = walkRow{null: r.Intn(5) == 0, v: r.Intn(7), id: i}
		}
		sort.Slice(rows, func(i, j int) bool { return walkLess(rows[i], rows[j]) })
		got := walkForward(rows, 1+r.Intn(15))
		if len(got) != len(rows) || !sameWalk(got, rows) {
			t.Fatalf("seed %d: forward walk has a duplicate or gap", seed)
		}
		back := walkBackward(rows, 1+r.Intn(15))
		if !sameWalk(back, rows) {
			t.Fatalf("seed %d: backward walk is not symmetric", seed)
		}
	}
}

func TestKeysetWalkTenThousandTies(t *testing.T) {
	rows := make([]walkRow, 10_000)
	for i := range rows {
		rows[i] = walkRow{v: 1, id: i}
	}
	if got := walkForward(rows, 97); !sameWalk(got, rows) {
		t.Fatal("tie walk has a duplicate or gap")
	}
}

func walkLess(a, b walkRow) bool {
	if a.null != b.null {
		return !a.null
	}
	if !a.null && a.v != b.v {
		return a.v < b.v
	}
	return a.id < b.id
}

func walkForward(rows []walkRow, size int) []walkRow {
	var out []walkRow
	var cursor *walkRow
	for {
		at := after(rows, cursor)
		if at == len(rows) {
			return out
		}
		end := at + size
		if end > len(rows) {
			end = len(rows)
		}
		out = append(out, rows[at:end]...)
		last := out[len(out)-1]
		cursor = &last
	}
}

func walkBackward(rows []walkRow, size int) []walkRow {
	var out []walkRow
	var cursor *walkRow
	for {
		end := before(rows, cursor)
		if end == 0 {
			return out
		}
		start := end - size
		if start < 0 {
			start = 0
		}
		out = append(rows[start:end], out...)
		first := rows[start]
		cursor = &first
	}
}

func after(rows []walkRow, cursor *walkRow) int {
	if cursor == nil {
		return 0
	}
	return sort.Search(len(rows), func(i int) bool { return walkLess(*cursor, rows[i]) })
}

func before(rows []walkRow, cursor *walkRow) int {
	if cursor == nil {
		return len(rows)
	}
	return sort.Search(len(rows), func(i int) bool { return !walkLess(rows[i], *cursor) })
}

func sameWalk(a, b []walkRow) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

package oracle

import (
	"bytes"
	"fmt"
	"maps"
	"math/bits"
	"net/http"
	"slices"
)

// CompareResponses asserts that a hidden resource answers exactly like a nonexistent one: both are 404 (an equal 200, 403 or 5xx proves
// nothing or leaks), byte-identical body (and so the same size class), and the same ordered headers except Date and X-Request-Id.
func CompareResponses(name string, hidden, absent Response) []Finding {
	var out []Finding
	add := func(k Kind, d string) { out = append(out, Finding{Endpoint: name, Kind: k, Detail: d}) }
	for _, s := range []struct {
		who string
		r   Response
	}{{"hidden", hidden}, {"absent", absent}} {
		if s.r.Status != http.StatusNotFound {
			add(KindStatus, fmt.Sprintf("%s answered %d, want 404", s.who, s.r.Status))
		}
	}
	if hidden.Status != absent.Status {
		add(KindStatus, fmt.Sprintf("hidden %d, absent %d", hidden.Status, absent.Status))
	}
	if !bytes.Equal(hidden.Body, absent.Body) {
		add(KindBody, fmt.Sprintf("hidden %d bytes, absent %d bytes, first difference at offset %d", len(hidden.Body), len(absent.Body), firstDiff(hidden.Body, absent.Body)))
		if sizeClass(len(hidden.Body)) != sizeClass(len(absent.Body)) {
			add(KindSize, fmt.Sprintf("hidden class %d, absent class %d", sizeClass(len(hidden.Body)), sizeClass(len(absent.Body))))
		}
	}
	return append(out, compareHeaders(name, hidden.Header, absent.Header)...)
}

func firstDiff(a, b []byte) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

func sizeClass(n int) int { return bits.Len(uint(n)) }

// orderDetail names lengths and the first differing index only, never the observed values.
func orderDetail(before, after []string) string {
	i := 0
	for i < len(before) && i < len(after) && before[i] == after[i] {
		i++
	}
	return fmt.Sprintf("sort order changed: %d -> %d items, first difference at index %d", len(before), len(after), i)
}

// CompareObservations asserts a hidden fixture changed no count, group count, sort order, cursor or moved_to.
func CompareObservations(name string, before, after Observation) []Finding {
	var out []Finding
	add := func(k Kind, d string) { out = append(out, Finding{Endpoint: name, Kind: k, Detail: d}) }
	if !maps.Equal(before.Counts, after.Counts) {
		add(KindCount, "a count changed after the hidden fixture")
	}
	if !maps.EqualFunc(before.Groups, after.Groups, maps.Equal) {
		add(KindGroup, "a group count changed after the hidden fixture")
	}
	if !slices.Equal(before.Order, after.Order) {
		add(KindOrder, orderDetail(before.Order, after.Order))
	}
	if !slices.Equal(before.Cursors, after.Cursors) {
		add(KindCursor, "a cursor changed after the hidden fixture")
	}
	if !maps.Equal(before.MovedTo, after.MovedTo) {
		add(KindMoved, "moved_to changed after the hidden fixture")
	}
	return out
}

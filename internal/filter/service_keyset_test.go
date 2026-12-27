package filter

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
)

func TestKeysetMixedDirections(t *testing.T) {
	o, _ := CompileOrder(EntityIssue, Ordering{ID: "priority"})
	c := openedCursor(t, "priority", Forward, []any{3, time.Unix(2, 0)})
	where, args, err := KeysetAt(o, c, Forward, 9)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(where, "i.priority_sort > $9") || !strings.Contains(where, "i.updated_at < $11") {
		t.Fatalf("unexpected predicate: %s", where)
	}
	if len(args) != 6 || args[len(args)-1] != c.ID {
		t.Fatalf("args = %#v", args)
	}
}

func TestKeysetNullPhases(t *testing.T) {
	o, _ := CompileOrder(EntityIssue, Ordering{ID: "due_date"})
	id := uuid.New()
	date := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		data any
		dir  Direction
		want string
	}{
		{"forward non-null", date, Forward, "i.due_date > $1::date OR i.due_date IS NULL"},
		{"forward null", nil, Forward, "i.id > $2::uuid"},
		{"backward null", nil, Backward, "i.due_date IS NOT NULL"},
		{"backward non-null", date, Backward, "i.due_date < $1::date"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := openedCursor(t, "due_date", tc.dir, []any{tc.data})
			c.ID = id
			where, _, err := Keyset(o, c, tc.dir)
			if err != nil || !strings.Contains(where, tc.want) {
				t.Fatalf("where = %q, err = %v", where, err)
			}
		})
	}
}

func openedCursor(t *testing.T, order string, dir Direction, data []any) *Cursor {
	t.Helper()
	ring, _ := cursorkey.New(make([]byte, 32))
	b := testBinding(t, order, dir)
	now := time.Now().UTC()
	token, err := SealCursorAt(ring, b, Cursor{Data: data, Now: now, ID: uuid.New()}, now)
	if err != nil {
		t.Fatal(err)
	}
	c, err := OpenCursorAt(ring, b, token, now)
	if err != nil {
		t.Fatal(err)
	}
	return &c
}

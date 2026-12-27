package filter

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
)

func TestCursorSealsQueryContext(t *testing.T) {
	ring, _ := cursorkey.New(make([]byte, 32))
	b := testBinding(t, "due_date", Forward)
	now := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	c := Cursor{Data: []any{"2026-12-27"}, Now: now, ID: uuid.New()}
	token, err := SealCursorAt(ring, b, c, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenCursorAt(ring, b, token, now.Add(time.Hour))
	if err != nil || got.Data[0].(time.Time).Format("2006-01-02") != "2026-12-27" {
		t.Fatalf("open = %#v, %v", got, err)
	}
	for _, other := range []CursorBinding{
		withDirection(b, Backward), withEntity(b, EntityProject), withViewer(b, uuid.New()), withView(b, uuid.New()), withDescending(t, b),
	} {
		if _, err := OpenCursorAt(ring, other, token, now); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("replay was accepted: %v", err)
		}
	}
}

func TestCursorExpiryAndTampering(t *testing.T) {
	ring, _ := cursorkey.New(make([]byte, 32))
	b := testBinding(t, "updated_at", Forward)
	now := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	c := Cursor{Data: []any{now}, Now: now, ID: uuid.New()}
	token, _ := SealCursorAt(ring, b, c, now)
	if _, err := OpenCursorAt(ring, b, token, now.Add(CursorTTL+time.Nanosecond)); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("expired cursor: %v", err)
	}
	last := byte('A')
	if token[len(token)-1] == last {
		last = 'B'
	}
	if _, err := OpenCursorAt(ring, b, token[:len(token)-1]+string(last), now); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("tampering: %v", err)
	}
}

func TestCursorRejectsWrongPositionType(t *testing.T) {
	ring, _ := cursorkey.New(make([]byte, 32))
	b := testBinding(t, "priority", Forward)
	c := Cursor{Data: []any{"not-an-int"}, Now: time.Now(), ID: uuid.New()}
	if _, err := SealCursor(ring, b, c); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("wrong type: %v", err)
	}
}

func testBinding(t *testing.T, order string, direction Direction) CursorBinding {
	t.Helper()
	o, err := CompileOrder(EntityIssue, Ordering{ID: order})
	if err != nil {
		t.Fatal(err)
	}
	return CursorBinding{Workspace: uuid.New(), Entity: EntityIssue, Order: o, Direction: direction, ViewerID: uuid.New(), FilterHash: "deadbeef"}
}

func withDirection(b CursorBinding, d Direction) CursorBinding { b.Direction = d; return b }
func withEntity(b CursorBinding, e Entity) CursorBinding       { b.Entity = e; return b }
func withViewer(b CursorBinding, u uuid.UUID) CursorBinding    { b.ViewerID = u; return b }
func withView(b CursorBinding, v uuid.UUID) CursorBinding      { b.ViewID = v; return b }

func withDescending(t *testing.T, b CursorBinding) CursorBinding {
	t.Helper()
	o, err := CompileOrder(b.Entity, Ordering{ID: b.Order.ID, Desc: true})
	if err != nil {
		t.Fatal(err)
	}
	b.Order = o
	return b
}

package events

import (
	"testing"

	"github.com/google/uuid"
)

func changeEvt(typ string, id uuid.UUID, et, action string, ch ...string) Event {
	e := evt(typ, id)
	e.IdempotencyKey = IKExternal(typ, action+et+id.String()[:4]+string(rune('a'+len(ch))))
	e.Change = &ChangeSpec{EntityType: et, Action: action, Channels: ch}
	return e
}

func TestChangeLogCoalescingRULE12(t *testing.T) {
	a := newID()
	cases := []struct {
		name    string
		actions []string
		want    string
	}{
		{"create+update=create", []string{"create", "update"}, "create"},
		{"update+remove=remove", []string{"update", "remove"}, "remove"},
		{"create+update+update=create", []string{"create", "update", "update"}, "create"},
		{"create+remove=remove", []string{"create", "remove"}, "remove"},
		{"update+update=update", []string{"update", "update"}, "update"},
		{"single remove", []string{"remove"}, "remove"},
		{"update+create=create", []string{"update", "create"}, "create"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &rec{}
			ctx := ctxFor(ws1, deps())
			u := Begin(ctx, r, UnitOpts{})
			for i, act := range c.actions {
				e := changeEvt("issue.updated", a, "Issue", act)
				e.IdempotencyKey = IKVersion(a, i)
				if err := u.Emit(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := u.Seal(ctx); err != nil {
				t.Fatal(err)
			}
			rows := r.of("change")
			if len(rows) != 1 || rows[0].Args[5] != c.want || len(r.of("outbox")) != len(c.actions) {
				t.Fatalf("change rows %d action %v, outbox %d", len(rows), rows[0].Args[5], len(r.of("outbox")))
			}
		})
	}
}

func TestChangeLogEntitiesStaySeparate(t *testing.T) {
	a, b := newID(), newID()
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	for i, e := range []Event{changeEvt("issue.updated", a, "Issue", "update", "ws"), changeEvt("issue.updated", b, "Issue", "create", "ws", "user"),
		changeEvt("issue.updated", a, "Config", "update"), changeEvt("issue.updated", a, "Issue", "update", "ws", "inbox")} {
		e.IdempotencyKey = IKVersion(a, i)
		if err := u.Emit(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = u.Seal(ctx)
	rows := r.of("change")
	if len(rows) != 3 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, want := range []struct {
		et string
		id uuid.UUID
		ch []string
	}{{"Issue", a, []string{"ws", "inbox"}}, {"Issue", b, []string{"ws", "user"}}, {"Config", a, nil}} {
		got := rows[i].Args
		if got[2] != i || got[3] != want.et || got[4] != want.id || len(got[8].([]string)) != len(want.ch) {
			t.Errorf("row %d: %v", i, got)
		}
	}
}

func TestChangeLogSharesSyncID(t *testing.T) {
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	_ = u.Emit(ctx, changeEvt("issue.updated", newID(), "Issue", "update"))
	_ = u.Emit(ctx, changeEvt("issue.updated", newID(), "Issue", "update"))
	id, _ := u.Seal(ctx)
	for _, row := range r.of("change") {
		if row.Args[1] != id || row.Args[0] != ws1 {
			t.Fatalf("%v", row.Args)
		}
	}
}

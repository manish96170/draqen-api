package outbox_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/outbox"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var ws = uuid.MustParse("11111111-1111-4111-8111-111111111111")

type tx struct {
	db.Parts
	sql []string
}

func (t *tx) SendBatch(_ context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, q := range b.QueuedQueries {
		t.sql = append(t.sql, q.SQL)
	}
	return &res{}
}
func (t *tx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}
func (t *tx) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, nil }
func (t *tx) QueryRow(context.Context, string, ...any) pgx.Row        { return nil }
func (t *tx) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, nil
}
func (t *tx) OnCommit(func(context.Context)) {}
func (t *tx) Raw() pgx.Tx                    { return nil }

type res struct{}

func (*res) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, nil }
func (*res) Query() (pgx.Rows, error)         { return nil, nil }
func (*res) QueryRow() pgx.Row                { return row{} }
func (*res) Close() error                     { return nil }
func (*res) Tx() pgx.Tx                       { return nil }

type row struct{}

func (row) Scan(d ...any) error { *(d[0].(*int64)) = 5; return nil }

func cat(string) (events.CatEvent, bool) {
	return events.CatEvent{Type: "kb_article.updated", Visibility: "internal", Idempotency: "V", Ordering: "E"}, true
}

func event() events.Event {
	id := uuid.New()
	v := 2
	return events.Event{Type: "kb_article.updated", Entity: events.EntityRef{Type: "kb_article", ID: id, Version: &v},
		Payload: map[string]any{"v": 1}, IdempotencyKey: events.IKVersion(id, v)}
}

func ctx() context.Context {
	c := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws})
	c = reqctx.WithActor(c, reqctx.Actor{WorkspaceID: ws, MemberType: "internal", ActorType: "user"})
	return events.WithDeps(c, events.Deps{Catalogue: cat})
}

// Each sibling spelling of F00 2.3 compiles and ends in one outbox row on the Unit of the transaction.
func TestSpellingsCompileAndWrite(t *testing.T) {
	c := ctx()
	t1, t2, t3, t4, t5 := &tx{}, &tx{}, &tx{}, &tx{}, &tx{}
	steps := []struct {
		tx *tx
		do func(db.Tx) error
	}{
		{t1, func(x db.Tx) error { return outbox.Append(c, x, event()) }},                                    // F04
		{t2, func(x db.Tx) error { return outbox.Emit(c, x, event()) }},                                      // F10, F13
		{t3, func(x db.Tx) error { events.Begin(c, x, events.UnitOpts{}); return outbox.Write(x, event()) }}, // F09, F15 with a Unit begun
		{t4, func(x db.Tx) error { return outbox.EmitAll(c, x, []events.Event{event(), event()}) }},          // F21
		{t5, func(x db.Tx) error {
			events.Begin(c, x, events.UnitOpts{})
			v := 2
			id := uuid.New()
			return outbox.Write(x, events.Envelope{Type: "kb_article.updated", Entity: events.EntityRef{Type: "kb_article", ID: id, Version: &v}, Payload: []byte(`{"v":1}`)})
		}},
	}
	for i, s := range steps {
		if err := s.do(s.tx); err != nil {
			t.Fatalf("spelling %d: %v", i, err)
		}
		if err := events.From(s.tx).Flush(c); err != nil {
			t.Fatal(err)
		}
		if len(s.tx.sql) < 2 {
			t.Fatalf("spelling %d wrote %d statements", i, len(s.tx.sql))
		}
	}
	if len(t4.sql) != 3 {
		t.Fatalf("EmitAll: %d statements", len(t4.sql))
	}
}

func TestRefusedSpellings(t *testing.T) {
	x := &tx{}
	if err := outbox.Write(x, "issue.triage_accepted", map[string]any{"v": 1}); !errors.Is(err, outbox.ErrUnsupportedSpelling) {
		t.Fatalf("%v", err)
	}
	if err := outbox.Write(x, 42); !errors.Is(err, outbox.ErrUnsupportedSpelling) {
		t.Fatalf("%v", err)
	}
	if err := outbox.Write(x, (*events.Event)(nil)); !errors.Is(err, outbox.ErrUnsupportedSpelling) {
		t.Fatalf("%v", err)
	}
	// ctx-less Write without a Unit begun on the transaction has no workspace to check against: refused
	if err := outbox.Write(&tx{}, event()); !errors.Is(err, events.ErrNoTxContext) {
		t.Fatalf("%v", err)
	}
	// an Envelope without a version carries no key
	if err := outbox.Emit(ctx(), &tx{}, func() events.Event { e := event(); e.IdempotencyKey = ""; return e }()); !errors.Is(err, events.ErrMissingIK) {
		t.Fatalf("%v", err)
	}
}

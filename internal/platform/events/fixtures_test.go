package events

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// rec is a recording db.Tx: it understands the five statements of the unit by their text, keeps one ordered trace, and applies rows only on commit.
type rec struct {
	db.Parts
	mu      sync.Mutex
	Trace   []string
	Rows    []q // statements queued so far in this transaction
	Next    int64
	FailOn  string // statement kind to fail ("audit", "alloc", "outbox", ...)
	hooks   []func(context.Context)
	Counter *int64 // shared workspace counter across transactions (nil: use Next)
}

type q struct {
	Kind string
	Args []any
}

func kind(sql string) string {
	switch {
	case strings.Contains(sql, "ops.next_sync_id"):
		return "alloc"
	case strings.Contains(sql, "audit.write"):
		return "audit"
	case strings.Contains(sql, "INTO outbox"):
		return "outbox"
	case strings.Contains(sql, "INTO change_log"):
		return "change"
	}
	return "issue"
}

func (r *rec) log(s string) { r.mu.Lock(); r.Trace = append(r.Trace, s); r.mu.Unlock() }

func (r *rec) of(k string) (out []q) {
	for _, x := range r.Rows {
		if x.Kind == k {
			out = append(out, x)
		}
	}
	return
}

func (r *rec) SendBatch(_ context.Context, b *pgx.Batch) pgx.BatchResults {
	r.mu.Lock()
	defer r.mu.Unlock()
	br := &batch{}
	for _, qq := range b.QueuedQueries {
		k := kind(qq.SQL)
		r.Trace = append(r.Trace, k)
		if r.FailOn == k {
			br.err = errors.New("boom secret-marker-xyz")
			break
		}
		r.Rows = append(r.Rows, q{k, qq.Arguments})
		if k == "alloc" {
			r.Next++
			br.val = r.Next
		}
	}
	return br
}

type batch struct {
	val int64
	err error
}

func (b *batch) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, b.err }
func (b *batch) Query() (pgx.Rows, error)         { return nil, errors.New("unused") }
func (b *batch) QueryRow() pgx.Row                { return row{b} }
func (b *batch) Close() error                     { return b.err }
func (b *batch) Tx() pgx.Tx                       { return nil }

type row struct{ b *batch }

func (r row) Scan(d ...any) error {
	if r.b.err != nil {
		return r.b.err
	}
	*(d[0].(*int64)) = r.b.val
	return nil
}

func (r *rec) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("unused")
}
func (r *rec) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("unused")
}
func (r *rec) QueryRow(context.Context, string, ...any) pgx.Row {
	return row{&batch{err: errors.New("unused")}}
}
func (r *rec) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, errors.New("unused")
}
func (r *rec) Raw() pgx.Tx { return nil }
func (r *rec) OnCommit(f func(context.Context)) {
	r.mu.Lock()
	r.hooks = append(r.hooks, f)
	r.mu.Unlock()
}

// commit runs the OnCommit hooks like db.WithTx after a successful commit.
func (r *rec) commit(ctx context.Context) {
	for _, h := range r.hooks {
		h(ctx)
	}
}

var _ db.Tx = (*rec)(nil)

var (
	ws1 = uuid.MustParse("11111111-1111-4111-8111-111111111111")
	ws2 = uuid.MustParse("22222222-2222-4222-8222-222222222222")
	at0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
)

// testCat is a stand-in catalogue for unit tests; the real one is exercised under the eventcat tag.
var testCat = map[string]CatEvent{
	"issue.created":          {Type: "issue.created", Visibility: "customer", Idempotency: "V", Ordering: "I", Topics: []string{"events-rules", "events-analytics"}},
	"issue.updated":          {Type: "issue.updated", Visibility: "customer", Idempotency: "V", Ordering: "I"},
	"comment.created":        {Type: "comment.created", Visibility: "internal", Idempotency: "V", Ordering: "E"},
	"role.published":         {Type: "role.published", Visibility: "internal", Idempotency: "V", Ordering: "W", Audit: true},
	"timer.fired":            {Type: "timer.fired", Visibility: "internal", Idempotency: "T", Ordering: "W"},
	"system.note":            {Type: "system.note", Visibility: "internal", Idempotency: "n/a", Ordering: "N"},
	"security.override_used": {Type: "security.override_used", Visibility: "internal", Idempotency: "N", Ordering: "W"},
}

func cat(t string) (CatEvent, bool) { c, ok := testCat[t]; return c, ok }

func ctxFor(ws uuid.UUID, d Deps) context.Context {
	ctx := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, User: uuid.New()})
	ctx = reqctx.WithActor(ctx, reqctx.Actor{WorkspaceID: ws, UserID: uuid.New(), MemberType: "internal", ActorType: "user"})
	return WithDeps(ctx, d)
}

func evt(typ string, id uuid.UUID) Event {
	v := 3
	return Event{Type: typ, Entity: EntityRef{Type: "issue", ID: id, Version: &v}, Scope: Scope{IssueID: id},
		Audience: Audience{Internal: true}, Payload: map[string]any{"v": 1, "title": "t"}, IdempotencyKey: IKVersion(id, v)}
}

func newID() uuid.UUID { return ids.New() }

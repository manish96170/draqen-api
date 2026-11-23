package visibility

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type team struct {
	id      uuid.UUID
	private bool
	deleted bool
	org     uuid.UUID
	members []uuid.UUID
}

// fakeQ answers the teams query like the SQL of 01 4.4 and records everything else.
type fakeQ struct {
	db.Querier
	teams   []team
	queries int
	execs   []string
	copied  int
}

func (f *fakeQ) Query(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
	f.queries++
	user, _ := uuid.Parse(args[1].(string))
	var org uuid.UUID
	if s, ok := args[2].(string); ok {
		org = uuid.MustParse(s)
	}
	assigned := map[string]bool{}
	for _, s := range args[3].([]string) {
		assigned[s] = true
	}
	var rows [][2]any
	for _, t := range f.teams {
		vis := !t.deleted && ((!t.private && (t.org == uuid.Nil || t.org == org || org == uuid.Nil)) || contains(t.members, user) || assigned[t.id.String()])
		rows = append(rows, [2]any{t.id, vis})
	}
	return &fakeRows{rows: rows, i: -1}, nil
}

func contains(s []uuid.UUID, x uuid.UUID) bool {
	for _, y := range s {
		if y == x {
			return true
		}
	}
	return false
}

func (f *fakeQ) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	f.execs = append(f.execs, sql)
	return pgconn.CommandTag{}, nil
}

func (f *fakeQ) CopyFrom(_ context.Context, _ pgx.Identifier, _ []string, src pgx.CopyFromSource) (int64, error) {
	for src.Next() {
		f.copied++
	}
	return int64(f.copied), nil
}

type fakeRows struct {
	pgx.Rows
	rows [][2]any
	i    int
}

func (r *fakeRows) Next() bool { r.i++; return r.i < len(r.rows) }
func (r *fakeRows) Close()     {}
func (r *fakeRows) Err() error { return nil }
func (r *fakeRows) Scan(d ...any) error {
	*(d[0].(*uuid.UUID)) = r.rows[r.i][0].(uuid.UUID)
	*(d[1].(*bool)) = r.rows[r.i][1].(bool)
	return nil
}

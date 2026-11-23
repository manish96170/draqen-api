package migrate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

type rec struct {
	sql  string
	args []any
}

type fakeExec struct {
	log    []rec
	failAt string
	err    error
}

func (e *fakeExec) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	e.log = append(e.log, rec{sql, args})
	if e.failAt != "" && strings.Contains(sql, e.failAt) {
		return pgconn.CommandTag{}, e.err
	}
	return pgconn.CommandTag{}, nil
}

func idxFile() File {
	return File{Module: "m", Version: 20260301000000, Name: "idx", Phase: Expand, NoTx: true, Checksum: "c", Up: []string{"CREATE INDEX CONCURRENTLY i ON t (a)", "CREATE INDEX CONCURRENTLY j ON t (b)"}}
}

func TestNoTxMarksDirtyThenClears(t *testing.T) {
	x := &fakeExec{}
	clk := clock.Fake(time.Unix(0, 0))
	r, err := applyNoTx(context.Background(), x, clk, idxFile(), "1.0.0", func() error { return nil })
	if err != nil || r.Dirty {
		t.Fatalf("%+v %v", r, err)
	}
	if len(x.log) != 4 || !strings.HasPrefix(x.log[0].sql, "INSERT") || x.log[0].args[7] != true || !strings.HasPrefix(x.log[3].sql, "UPDATE") || !strings.Contains(x.log[3].sql, "dirty = false") {
		t.Fatalf("order: %+v", x.log)
	}
}

func TestNoTxFailureLeavesRecordDirty(t *testing.T) {
	x := &fakeExec{failAt: "INDEX CONCURRENTLY j", err: &pgconn.PgError{Code: "23505", Message: "SECRET-MARKER", Detail: "SECRET-MARKER"}}
	_, err := applyNoTx(context.Background(), x, clock.Fake(time.Unix(0, 0)), idxFile(), "1.0.0", func() error { return nil })
	var se *StepError
	if !errors.As(err, &se) || se.Code != "23505" || strings.Contains(err.Error(), "SECRET-MARKER") {
		t.Fatalf("code only, never the foreign text: %v", err)
	}
	for _, l := range x.log {
		if strings.HasPrefix(l.sql, "UPDATE") {
			t.Fatal("dirty flag must not be cleared after a failure")
		}
	}
}

func TestApplyTxInsertsRecordLast(t *testing.T) {
	f := idxFile()
	f.NoTx = false
	x := &fakeExec{}
	if _, err := applyTx(context.Background(), x, clock.Fake(time.Unix(0, 0)), f, "1.0.0"); err != nil {
		t.Fatal(err)
	}
	if len(x.log) != 3 || !strings.HasPrefix(x.log[2].sql, "INSERT") || x.log[2].args[7] != false {
		t.Fatalf("%+v", x.log)
	}
	x = &fakeExec{failAt: "CREATE INDEX CONCURRENTLY i", err: errors.New("boom SECRET-MARKER")}
	_, err := applyTx(context.Background(), x, clock.Fake(time.Unix(0, 0)), f, "1.0.0")
	if err == nil || strings.Contains(err.Error(), "SECRET-MARKER") || len(x.log) != 1 {
		t.Fatalf("a failing statement must stop before the insert and hide foreign text: %v %+v", err, x.log)
	}
}

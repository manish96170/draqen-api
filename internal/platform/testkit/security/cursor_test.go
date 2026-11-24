//go:build dbtest

package security

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

// brokenRows streams n rows and then fails, the way a connection that drops halfway does.
type brokenRows struct {
	pgx.Rows
	n, seen int
}

func (b *brokenRows) Next() bool { b.seen++; return b.seen <= b.n }
func (b *brokenRows) Err() error { return errors.New("stream broken") }
func (b *brokenRows) Close()     {}

// TestEachReportsCursorErrors: a cursor that fails after partial output is an error, never an empty or partial inventory.
func TestEachReportsCursorErrors(t *testing.T) {
	seen := 0
	err := each(&brokenRows{n: 2}, func() error { seen++; return nil })
	if err == nil || seen != 2 {
		t.Fatalf("err=%v after %d rows: the broken stream must be reported", err, seen)
	}
}

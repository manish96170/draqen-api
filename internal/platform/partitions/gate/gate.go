// Package gate is the write gate of the DEFAULT partitions (data-model/06 14.3). partition_gate counts the rows of each DEFAULT partition, exactly, through the trigger ops.partition_default_guard:
// no role can read a DEFAULT partition across tenants (FORCE RLS, no policy), so the count is kept at write time. A table with a row in its DEFAULT
// partition is blocked; moving the rows out clears it. The tick never moves rows itself: re-homing is `Creator.Rehome` on the owner connection (`dq migrate rehome`).
// It is apart from the creator (package partitions) so that the migrate entrypoint, which runs the creator, does not link the request-side packages the gate needs.
package gate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// ErrMaintenance is the 503 a writer returns while the gate of a table it writes is blocked. Callers wrap with errors.Is.
var ErrMaintenance = apperr.New(apperr.CodeServiceUnavailable, "partition.gate.block")

// State is one table of partition_gate.
type State struct {
	Parent  string
	Rows    int64
	Blocked bool
	Since   time.Time // when the gate last flipped
}

// Alert is called by Report once per blocked table: OutboxAlert raises system.partition_default_used (06 14.3) from here.
type Alert func(ctx context.Context, s State) error

const (
	statesSQL = `SELECT parent_table, default_rows, state = 'block', flipped_at FROM partition_gate ORDER BY parent_table`
	// registered lists the managed tables of the registry that have no gate row: their DEFAULT partition is not watched.
	unwatchedSQL = `SELECT DISTINCT r.parent_table FROM partition_registry r LEFT JOIN partition_gate g ON g.parent_table = r.parent_table WHERE g.parent_table IS NULL ORDER BY 1`
)

// States reads every gate row.
func States(ctx context.Context, q sender) ([]State, error) {
	var out []State
	err := eachRow(ctx, q, statesSQL, nil, func(r pgx.Rows) error {
		var s State
		if err := r.Scan(&s.Parent, &s.Rows, &s.Blocked, &s.Since); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

// Check is the writer's gate: nil while every named table is open (every table when none is named), a wrapped ErrMaintenance while one is blocked, and an
// error for a name that has no gate row (fail closed: an unknown table is not an open one).
func Check(ctx context.Context, q sender, parents ...string) error {
	ss, err := States(ctx, q)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	var blocked []string
	for _, s := range ss {
		seen[s.Parent] = true
		if s.Blocked && (len(parents) == 0 || contains(parents, s.Parent)) {
			blocked = append(blocked, s.Parent)
		}
	}
	for _, p := range parents {
		if !seen[p] {
			return fmt.Errorf("partitions: %s has no partition_gate row", p)
		}
	}
	if len(blocked) > 0 {
		return fmt.Errorf("%w: default partition in use: %s", ErrMaintenance, strings.Join(blocked, ", "))
	}
	return nil
}

// Report is the tick of the system role: it calls alert for every blocked table and fails when a registered table is not watched by the gate.
func Report(ctx context.Context, q sender, alert Alert) ([]State, error) {
	ss, err := States(ctx, q)
	if err != nil {
		return nil, err
	}
	var blocked []State
	var errs []error
	for _, s := range ss {
		if !s.Blocked {
			continue
		}
		blocked = append(blocked, s)
		if alert != nil {
			if err := alert(ctx, s); err != nil {
				errs = append(errs, err)
			}
		}
	}
	err = eachRow(ctx, q, unwatchedSQL, nil, func(r pgx.Rows) error {
		var p string
		if err := r.Scan(&p); err != nil {
			return err
		}
		errs = append(errs, fmt.Errorf("partitions: registered table %s has no partition_gate row", p))
		return nil
	})
	return blocked, errors.Join(append(errs, err)...)
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

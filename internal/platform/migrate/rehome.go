package migrate

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// rehomer is implemented by the PostgreSQL store (the one with an owner connection).
type rehomer interface {
	Rehome(ctx context.Context, clk clock.Clock, budget time.Duration, table string) (partitions.RehomeResult, error)
}

// RehomeParams is one `migrate rehome` run: move the rows of one table's DEFAULT partition into their partitions, on the owner connection.
type RehomeParams struct {
	DSN    string
	Table  string
	Clock  clock.Clock   // nil means the system clock
	Budget time.Duration // zero means two minutes
	open   func(ctx context.Context, dsn string) (store, func(), error)
}

// Rehome is the re-homing procedure of docs/runbooks/partitions.md: all rows of the DEFAULT partition move in one transaction (or none do) and the write gate
// clears. A store without an owner connection has nothing to move.
func Rehome(ctx context.Context, p RehomeParams) (partitions.RehomeResult, error) {
	if p.DSN == "" {
		return partitions.RehomeResult{}, ErrNoDSN
	}
	open := p.open
	if open == nil {
		open = openPg
	}
	st, closeFn, err := open(ctx, p.DSN)
	if err != nil {
		return partitions.RehomeResult{}, err
	}
	defer closeFn()
	rh, ok := st.(rehomer)
	if !ok {
		return partitions.RehomeResult{Parent: p.Table}, nil
	}
	clk := p.Clock
	if clk == nil {
		clk = clock.System()
	}
	res, err := rh.Rehome(ctx, clk, p.Budget, p.Table)
	if err != nil {
		return res, &PartitionError{Err: err}
	}
	return res, nil
}

// Rehome runs the re-homing on this (owner) connection.
func (s *PgStore) Rehome(ctx context.Context, clk clock.Clock, budget time.Duration, table string) (partitions.RehomeResult, error) {
	return (&partitions.Creator{Clock: clk, DB: connBeginner{s.c}, Budget: budget}).Rehome(ctx, table)
}

// operands is the number of positional arguments of a subcommand.
func operands(cmd string) int {
	switch cmd {
	case "new":
		return 2 // <module> <name>
	case "rehome":
		return 1 // <table>
	}
	return 0
}

func (c CLI) rehome(ctx context.Context, dsn, table string, out io.Writer) error {
	res, err := Rehome(ctx, RehomeParams{DSN: dsn, Table: table, Clock: c.Clock, open: c.Open})
	for _, n := range res.Created {
		_, _ = fmt.Fprintf(out, "partitions created %s\n", n)
	}
	_, _ = fmt.Fprintf(out, "rehome %s moved %d existing %d\n", res.Parent, res.Moved, res.Existing)
	return err
}

package boot

import (
	"context"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// PartitionSummary is what a scheduled owner run reports: the partitions it created and how many already existed.
type PartitionSummary struct {
	Created  []string
	Existing int
	Dropped  []string
	Pending  int
	Refused  int
	Notices  []string
}

// PartitionsRun runs the partition creator on the owner connection; the default is migrate.Partitions (a test injects a fake).
type PartitionsRun func(ctx context.Context, p migrate.PartitionParams) (PartitionSummary, error)

func runPartitions(ctx context.Context, p migrate.PartitionParams) (PartitionSummary, error) {
	res, err := migrate.Partitions(ctx, p)
	return PartitionSummary{Created: res.Created, Existing: res.Existing, Dropped: res.Dropped, Pending: len(res.Pending), Refused: len(res.Refused), Notices: res.Notices}, err
}

// MigratePartitions is the entry of the scheduled owner job (docs/runbooks/partitions.md): it resolves the owner DSN like MigrateUp and runs only the partition
// step, which is idempotent and safe next to a running migrate. A failure becomes a SafeError, so the invocation fails and the scheduler retries it.
func MigratePartitions(ctx context.Context, in Inputs, run PartitionsRun) (PartitionSummary, error) {
	if run == nil {
		run = runPartitions
	}
	dsn, err := MigrateDSN(ctx, in.Lookup, in.SSM)
	if err != nil {
		return PartitionSummary{}, err
	}
	res, err := run(ctx, migrate.PartitionParams{DSN: dsn, AutoDrop: strings.TrimSpace(autoDrop(in))})
	if err != nil {
		return res, &SafeError{Class: "migrate", Msg: migrate.Reason(err), Cause: err}
	}
	return res, nil
}

func autoDrop(in Inputs) string {
	v, _ := in.Lookup(partitions.EnvAutoDrop)
	return v
}

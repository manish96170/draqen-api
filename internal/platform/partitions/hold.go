package partitions

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ErrHoldUnknown: whether a legal hold touches the partition cannot be evaluated, so it is not dropped (fail closed).
var ErrHoldUnknown = &Coded{Code: "partition_hold_unevaluable"}

// HoldChecker decides inside the drop transaction whether a partition may be dropped as far as legal holds go: nil means no hold applies; an error (any) means the
// hold cannot be evaluated or the partition is held, and the partition stays. The spec (06 14.3) wants held rows copied to <table>_held before the drop; that copy-out
// and the workspaces.legal_hold column do not exist in code yet, so the default checker refuses every drop until a real one is wired in.
type HoldChecker func(ctx context.Context, tx pgx.Tx, partition string) error

// NoHoldSource is the default HoldChecker: it refuses, because no hold mechanism exists to consult.
func NoHoldSource(_ context.Context, _ pgx.Tx, partition string) error {
	return &Coded{Code: ErrHoldUnknown.Code, Msg: partition + ": no legal hold source exists yet, so a hold cannot be ruled out"}
}

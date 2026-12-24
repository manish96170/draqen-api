package customers

import (
	"errors"
	"log/slog"

	"github.com/google/uuid"
)

// ConvOutcome is what a conversion gave: the one vocabulary of the inline write (service_build.go) and of the rebase job.
type ConvOutcome int

const (
	ConvOK ConvOutcome = iota
	// ConvMissingRate: the table has no rate for the currency (RULE-56): NULL base, stamped version, missing-rate notice.
	ConvMissingRate
	// ConvOverflow: the result does not fit bigint: NULL base, stamped version, counted and logged, NO missing-rate notice (the rate exists).
	ConvOverflow
)

// ConvertOutcome is the single conversion decision: base is nil for ConvMissingRate and ConvOverflow; any other error is returned.
func ConvertOutcome(t Table, cents int64, from string) (base *int64, out ConvOutcome, err error) {
	v, err := t.Convert(cents, from)
	switch {
	case err == nil:
		return &v, ConvOK, nil
	case errors.Is(err, ErrNoRate):
		return nil, ConvMissingRate, nil
	case errors.Is(err, ErrOverflow):
		return nil, ConvOverflow, nil
	}
	return nil, ConvOK, err
}

func logOverflow(ws uuid.UUID, rows int, where string) {
	slog.Warn("customers: ARR overflows the base column; stored without a base", "workspace_id", ws, "unconvertible", rows, "where", where)
}

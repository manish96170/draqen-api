package usage

import "errors"

var (
	ErrUnknownMetric = errors.New("usage: unknown metric")
	ErrNotGauge      = errors.New("usage: metric is not a gauge")
	ErrBadValue      = errors.New("usage: invalid value")
	ErrNoLimitRule   = errors.New("usage: metric has no limit rule")
	ErrNotExact      = errors.New("usage: metric is buffered, use Add")
	ErrExactOnly     = errors.New("usage: metric is exact, use AddExact")
)

package obs

import (
	"context"
	"time"
)

// Level is Minimal=0, Standard=1, Full=2.
type Level int

const (
	Minimal  Level = 0
	Standard Level = 1
	Full     Level = 2
)

// Dim is a metric dimension.
type Dim struct{ Key, Value string }

type Metrics interface {
	Count(ctx context.Context, name string, v float64, dims ...Dim)
	Timing(ctx context.Context, name string, d time.Duration, dims ...Dim)
}

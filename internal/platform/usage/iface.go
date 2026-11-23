package usage

import (
	"context"

	"github.com/google/uuid"
)

type Meter interface {
	Add(ctx context.Context, ws uuid.UUID, metric, dimension string, n int64) // buffered; never blocks the request
	Gauge(ctx context.Context, ws uuid.UUID, metric string, v int64)
	Used(ctx context.Context, ws uuid.UUID, metric, dimension string) int64 // cached copy (30 s) + local unflushed buffer
	Flush(ctx context.Context) error                                        // end of every Lambda invocation and on shutdown
}

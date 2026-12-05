package boot

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

// FlushTimeout bounds the closing flush of usage, limiter and pools after SIGTERM (cmd/server drains for 25 s first, F00 8.11).
const FlushTimeout = 10 * time.Second

// Flush closes the App (usage buffer and limiter flush, then the pools) on a context that outlives the cancelled one.
func Flush(ctx context.Context, app *bootstrap.App) error {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), FlushTimeout)
	defer cancel()
	return app.Close(c)
}

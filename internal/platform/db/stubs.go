package db

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const stub = "db: not implemented (F00-U05)"

// Open never dials; the pool is created lazily on the first query.
func Open(ctx context.Context, cfg Config, clk clock.Clock) (DB, error) { panic(stub) }

// FromEnv reads DB_MODE and the DSN variables (section 8.12).
func FromEnv() (Config, error) { panic(stub) }

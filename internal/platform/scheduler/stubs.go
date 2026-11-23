package scheduler

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const stub = "scheduler: not implemented (F00-U16)"

func Register(t Tick) { panic(stub) }

// Run is the container-mode in-process ticker with advisory-lock leader election per tick name.
func Run(ctx context.Context, q db.DB) error { panic(stub) }

// Handle is the Lambda scheduler entry: EventBridge Scheduler payload {"tick":"tick-sla","due":"..."}.
func Handle(ctx context.Context, name string, due time.Time) error { panic(stub) }

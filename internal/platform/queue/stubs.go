package queue

import (
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const stub = "queue: not implemented (F00-U14, U15)"

// Permanent marks an error as non-retryable.
func Permanent(err error) error { panic(stub) }

// NewPostgres uses the jobs table with SELECT ... FOR UPDATE SKIP LOCKED.
func NewPostgres(d db.DB, clk clock.Clock, opts PGOpts) Queue { panic(stub) }

// NewSQS publishes with SendMessageBatch (10); urls maps queue name to URL.
func NewSQS(client SQSAPI, urls map[string]string, clk clock.Clock) Queue { panic(stub) }

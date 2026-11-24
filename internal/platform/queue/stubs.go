package queue

import (
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const stub = "queue: not implemented (F00-U15)"

// NewSQS publishes with SendMessageBatch (10); urls maps queue name to URL.
func NewSQS(client SQSAPI, urls map[string]string, clk clock.Clock) Queue { panic(stub) }

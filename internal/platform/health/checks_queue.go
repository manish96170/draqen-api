package health

import "context"

// ComponentQueue is the component name of the queue check.
const ComponentQueue = "queue"

// QueueCheck wraps a cheap queue probe (an SQS GetQueueAttributes or a Postgres queue depth read) supplied by the caller.
func QueueCheck(ping func(ctx context.Context) error) Check { return Check(ping) }

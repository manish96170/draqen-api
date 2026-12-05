package main

import (
	"context"
	"errors"
	"strings"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/adapters"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// errUnservedQueue carries no message id or ARN: both come from the event.
var errUnservedQueue error = &boot.SafeError{Class: "queue", Msg: "worker: a record comes from a queue this role does not serve"}

type sqsHandler = func(context.Context, adapters.SQSEvent) (adapters.SQSEventResponse, error)

// queueOf is the logical queue of an event source ARN: arn:aws:sqs:<region>:<account>:dq-<stage>-<queue>[.fifo].
func queueOf(arn, stage string) (string, bool) {
	name := arn[strings.LastIndex(arn, ":")+1:]
	rest, ok := strings.CutPrefix(name, "dq-"+stage+"-")
	return strings.TrimSuffix(rest, ".fifo"), ok && rest != ""
}

// lambdaHandler routes the records of an invocation to the SQSHandler of their queue (the event source mapping names the queue only by its
// ARN). A record of an unknown queue fails and the invocation reports the error, so it is retried and finally dead-lettered, never dropped.
func lambdaHandler(hs map[string]queue.Handler, stage string, onDead boot.DeadRecorder) (sqsHandler, error) {
	per := map[string]sqsHandler{}
	for q, h := range hs {
		s, err := adapters.SQSHandler(h, adapters.SQSOptions{Queue: q, MaxReceive: maxReceive(q), OnDead: onDead})
		if err != nil {
			return nil, err
		}
		per[q] = s
	}
	return func(ctx context.Context, ev adapters.SQSEvent) (adapters.SQSEventResponse, error) {
		resp := adapters.SQSEventResponse{BatchItemFailures: []adapters.SQSBatchItemFailure{}}
		byQueue := map[string][]adapters.SQSMessage{}
		var errs []error
		for _, rec := range ev.Records {
			q, ok := queueOf(rec.EventSourceARN, stage)
			if per[q] == nil || !ok {
				resp.BatchItemFailures = append(resp.BatchItemFailures, adapters.SQSBatchItemFailure{ItemIdentifier: rec.MessageID})
				errs = append(errs, errUnservedQueue)
				continue
			}
			byQueue[q] = append(byQueue[q], rec)
		}
		for q, recs := range byQueue {
			r, err := per[q](ctx, adapters.SQSEvent{Records: recs})
			resp.BatchItemFailures = append(resp.BatchItemFailures, r.BatchItemFailures...)
			errs = append(errs, err)
		}
		return resp, errors.Join(errs...)
	}, nil
}

package awssdk

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// SQSClient is the one SDK call SQS needs; *sqs.Client satisfies it.
type SQSClient interface {
	SendMessageBatch(ctx context.Context, in *sqs.SendMessageBatchInput, opts ...func(*sqs.Options)) (*sqs.SendMessageBatchOutput, error)
}

// SQS implements queue.SQSAPI over SendMessageBatch. An entry the service rejects is reported in BatchResult.Failed (a sender fault is not
// retryable); a failed call is an error and no entry result is known.
type SQS struct{ C SQSClient }

func (s SQS) SendBatch(ctx context.Context, queueURL string, entries []queue.BatchEntry) (queue.BatchResult, error) {
	if s.C == nil {
		return queue.BatchResult{}, errors.New("awssdk: no SQS client")
	}
	req := make([]types.SendMessageBatchRequestEntry, len(entries))
	for i, e := range entries {
		req[i] = types.SendMessageBatchRequestEntry{Id: &e.ID, MessageBody: &e.Body, DelaySeconds: delaySeconds(e.Delay)}
		if e.GroupID != "" {
			req[i].MessageGroupId = &e.GroupID
		}
		if e.DedupeID != "" {
			req[i].MessageDeduplicationId = &e.DedupeID
		}
	}
	out, err := s.C.SendMessageBatch(ctx, &sqs.SendMessageBatchInput{QueueUrl: &queueURL, Entries: req})
	if err != nil {
		return queue.BatchResult{}, errors.New("awssdk: sqs SendMessageBatch failed: " + errClass(err))
	}
	var res queue.BatchResult
	for _, f := range out.Failed {
		res.Failed = append(res.Failed, queue.BatchFailure{ID: str(f.Id), Code: str(f.Code), Message: str(f.Message), Retryable: !f.SenderFault})
	}
	return res, nil
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// delaySeconds converts a delay to SQS seconds; the queue port limits it to 15 minutes, and a larger value is clamped, never wrapped.
func delaySeconds(d time.Duration) int32 {
	switch s := int64(d / time.Second); {
	case s <= 0:
		return 0
	case s >= math.MaxInt32:
		return math.MaxInt32
	default:
		return int32(s)
	}
}

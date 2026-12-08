package boot

import (
	"strconv"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

const (
	envJobsSQS        = "JOBS_SQS_POINTER"
	envJobsSQSVisible = "JOBS_SQS_VISIBILITY_TIMEOUT"
	maxVisibility     = 12 * time.Hour // the SQS maximum
)

// JobsSQSConfig is the explicit switch of SQS job delivery (F00-U120). Visibility is the visibility timeout the operator configured on the job queues.
type JobsSQSConfig struct {
	Enabled    bool
	Visibility time.Duration
}

func jobsSQSErr(msg string, cause error) error {
	return &SafeError{Class: "config", Msg: msg, Cause: cause}
}

// parseJobsSQS reads JOBS_SQS_POINTER: the jobs worker resolves {"v":1,"job_id":...} messages through the claim-by-id function. It is off unless it is
// exactly a true boolean, a malformed value stops the start, and it is refused without QUEUE_MODE=sqs and the Lambda runtime (the only place an SQS event
// source drives the worker). When on it also needs JOBS_SQS_VISIBILITY_TIMEOUT (a Go duration, the visibility timeout of the job queues): it must be at least
// the claim lease (queue.DefaultLease), or a redelivery would arrive while the crashed claim still holds the job, be acked as leased, and the job would wait
// for the reaper. A visibility timeout without the switch is refused rather than half applied.
func parseJobsSQS(get func(string) string, q bootstrap.QueueMode, lambda bool) (JobsSQSConfig, error) {
	raw, vis := get(envJobsSQS), get(envJobsSQSVisible)
	on := false
	if raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return JobsSQSConfig{}, jobsSQSErr(envJobsSQS+" must be a boolean", err)
		}
		on = b
	}
	if !on {
		if vis != "" {
			return JobsSQSConfig{}, jobsSQSErr(envJobsSQSVisible+" needs "+envJobsSQS+"=true", nil)
		}
		return JobsSQSConfig{}, nil
	}
	if q != bootstrap.QueueSQS || !lambda {
		return JobsSQSConfig{}, jobsSQSErr(envJobsSQS+" needs QUEUE_MODE=sqs inside Lambda", nil)
	}
	d, err := time.ParseDuration(vis)
	if err != nil || d < queue.DefaultLease || d > maxVisibility {
		return JobsSQSConfig{}, jobsSQSErr(envJobsSQSVisible+" must be the queues' visibility timeout, a duration from the claim lease ("+queue.DefaultLease.String()+") to 12h", err)
	}
	return JobsSQSConfig{Enabled: true, Visibility: d}, nil
}

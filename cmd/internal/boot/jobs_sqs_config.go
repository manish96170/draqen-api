package boot

import (
	"strconv"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

const envJobsSQS = "JOBS_SQS_POINTER"

// parseJobsSQS reads JOBS_SQS_POINTER, the explicit switch of SQS job delivery (F00-U120): the jobs worker resolves {"v":1,"job_id":...} messages through
// the claim-by-id function. It is off unless it is exactly a true boolean, a malformed value stops the start, and it is refused without QUEUE_MODE=sqs and
// the Lambda runtime (the only place an SQS event source drives the worker), so it is never half applied.
func parseJobsSQS(get func(string) string, q bootstrap.QueueMode, lambda bool) (bool, error) {
	raw := get(envJobsSQS)
	if raw == "" {
		return false, nil
	}
	on, err := strconv.ParseBool(raw)
	if err != nil {
		return false, &SafeError{Class: "config", Msg: envJobsSQS + " must be a boolean", Cause: err}
	}
	if on && (q != bootstrap.QueueSQS || !lambda) {
		return false, &SafeError{Class: "config", Msg: envJobsSQS + " needs QUEUE_MODE=sqs inside Lambda"}
	}
	return on, nil
}

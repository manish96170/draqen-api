package jobs

import (
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// NewPointerRunner is the queue.Handler of a jobs queue in SQS mode: the message is {"v":1,"job_id":...}, the job is claimed by id through
// ops.claim_job_by_id (token fenced, the payload goes to the claimant only) and r.Handle runs the registered handler of its kind, with the heartbeat
// of the claim as Run.Heartbeat. claimer is the *queue.PG of the worker's system pool.
func NewPointerRunner(claimer queue.ByIDRunner, r *Runner) queue.Handler {
	return queue.PointerHandler(claimer, r.Handle)
}

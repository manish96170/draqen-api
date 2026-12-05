package boot

import (
	"slices"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// jobQueues is events.md section 5.2 (the job queues of worker-jobs). There is no generated job queue table in the repository, so the list is
// here; the event queues come from the route table of the events package.
var jobQueues = []string{"jobs-import", "jobs-export", "jobs-reports", "jobs-bulk", "jobs-translate", "jobs-index", "jobs-maintenance"}

// EventQueues lists the queues of events.md section 5.1 (the queue names of the route table), sorted and without duplicates.
func EventQueues() []string {
	var qs []string
	for _, t := range events.Topics() {
		if r, err := events.RouteOf(t); err == nil && !slices.Contains(qs, r.Queue) {
			qs = append(qs, r.Queue)
		}
	}
	slices.Sort(qs)
	return qs
}

// JobQueues lists the queues of events.md section 5.2.
func JobQueues() []string { return slices.Clone(jobQueues) }

// QueueNames is what QUEUE_URL_PREFIX expands into dq-<stage>-<name>. The FIFO SIEM queue is left out: its URL ends in .fifo, which the prefix
// cannot know, so it must come from QUEUE_URLS_JSON (a missing URL fails at the first send, a wrong one would send to a queue that is not there).
func QueueNames() []string {
	var qs []string
	for _, q := range append(EventQueues(), jobQueues...) {
		if !strings.HasPrefix(q, "events-audit-siem") {
			qs = append(qs, q)
		}
	}
	return qs
}

package partitions

import "time"

// Span is one partition to exist: its name and the half-open range [From, To).
type Span struct {
	Name     string
	From, To time.Time
}

// Spans lists every partition from the one containing now up to and including the one containing the horizon.
func (t Table) Spans(now time.Time) []Span {
	var out []Span
	horizon := t.Horizon(now)
	for s := t.Start(now); !s.After(horizon); s = t.Next(s) {
		out = append(out, Span{t.Name(s), s, t.Next(s)})
	}
	return out
}

// Result reports one run. Truncated means the time budget ended before every table was covered; the next run continues.
type Result struct {
	Created   []string
	Existing  int
	Regranted int // grants the parent holds that an older partition lacked, applied by healGrants
	Truncated bool
	// The drop job (F00-B97): Dropped were dropped, Pending are droppable but inside the alert window, Refused were kept (no retention, hold not evaluable).
	Dropped, Pending, Refused []string
	Notices                   []string // one line per record the job wrote to partition_job_log (flips, first notice, refusals)
}

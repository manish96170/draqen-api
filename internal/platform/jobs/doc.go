// Package jobs enqueues and registers background jobs inside the business transaction (F00 2.2 platform/jobs).
//
// Owner feature: F00. Implemented by U14. Enqueue inserts the jobs row in the caller's tx; tx.OnCommit publishes (never for correctness);
// tick-jobs republishes undispatched rows (D-F00-6). Frozen by U00: signatures only.
package jobs

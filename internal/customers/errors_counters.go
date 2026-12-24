package customers

import "errors"

var (
	// ErrReconcileRetryLater: customers stayed locked by other transactions through the verified retry passes; every other batch is committed. The queue runs
	// the job again through its normal failure path (bounded attempts, dead letter); a fenced "defer without an attempt" is QD-12 (lane A).
	ErrReconcileRetryLater = errors.New("customers: counters_reconcile: rows are locked, retry later")
	// ErrRefreshRetryLater: the customer row is held by another transaction; the refresh recomputes from current data, so a later run repairs it.
	ErrRefreshRetryLater = errors.New("customers: counters_refresh: row is locked, retry later")
	// ErrBadCounters: a counters job without a workspace or with a payload it cannot read, or a consumer without its ports.
	ErrBadCounters = errors.New("customers: bad counters job")
)

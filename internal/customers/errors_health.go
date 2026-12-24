package customers

import "errors"

var (
	// ErrHealthRetryLater: customers stayed locked by other transactions through the retry passes; every other batch is committed. The queue's bounded
	// retries and dead letter apply (the fenced deferral without an attempt is QD-12, lane A).
	ErrHealthRetryLater = errors.New("customers: health_recompute: rows are locked, retry later")
	// ErrBadHealth: a health job without a workspace or with an unreadable payload, or a consumer without its ports.
	ErrBadHealth = errors.New("customers: bad health job")
)

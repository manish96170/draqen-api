package authzinv

import "errors"

var (
	// ErrBadScope: a scope outside workspace, team, user and customer.
	ErrBadScope = errors.New("authzinv: unknown scope")
	// ErrNothingDirty: MarkDirty without a scope and without a user.
	ErrNothingDirty = errors.New("authzinv: nothing marked dirty")
	// ErrTooLate: MarkDirty after the commit hook already ran for this transaction; the change would commit without its bump.
	ErrTooLate = errors.New("authzinv: the commit hook already ran in this transaction")
	// ErrSealedFirst: events sealed the transaction before the hook ran (the sync_id is allocated); bumping now would break the lock order.
	ErrSealedFirst = errors.New("authzinv: the transaction was sealed before the invalidation hook; call authzinv.Begin earlier")
	// ErrNoTxContext: no transaction context or a transaction that cannot host a commit hook.
	ErrNoTxContext = errors.New("authzinv: no transaction context (run inside db.WithTx)")
	// ErrNoDropper: the consumer needs a cache dropper; without one it would ack events and drop nothing.
	ErrNoDropper = errors.New("authzinv: consumer needs a CacheDropper")
)

package authzcache

import "errors"

var (
	// ErrTenantMismatch: the transaction in ctx belongs to another workspace than the one asked for (never answered from either cache).
	ErrTenantMismatch = errors.New("authzcache: the transaction is not the tenant of the requested workspace")
	// ErrQuerierMismatch: the querier is not the transaction in ctx; a read through another transaction (for example a writing one of the same
	// workspace) could publish uncommitted state to the shared cache, so it is refused before any statement (F02-03 follow-up, as F00-U66 round 2).
	ErrQuerierMismatch = errors.New("authzcache: the querier is not the transaction of the context")
	// ErrWorkspaceNotVisible: the workspace row is not visible to the transaction (unknown workspace or RLS).
	ErrWorkspaceNotVisible = errors.New("authzcache: workspace not visible")
	// ErrEpochRaced: an epoch bump raced every load attempt; the caller retries the request.
	ErrEpochRaced = errors.New("authzcache: authorization epoch kept changing while loading")
	// ErrEpochRewound: the stored epoch is older than the pair this transaction started with (stale replica or corrupted row); fail closed.
	ErrEpochRewound = errors.New("authzcache: authorization epoch is older than the one the request started with")
	// ErrBadCondition: a role_permissions.condition is not the v1 JSON object.
	ErrBadCondition = errors.New("authzcache: malformed role_permissions.condition")
)

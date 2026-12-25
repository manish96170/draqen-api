package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// lockLinked is steps 0c to 4 of a writer that touches every link of one request: pre-read the issue ids, lock the issue rows FOR SHARE ascending, lock
// the request FOR UPDATE, re-read the links; a set that grew (a link added between the pre-read and the lock) is ErrLinksChanged (a fresh transaction
// retries). It returns the locked request and the issue ids, whose support rows are then locked.
func (s *Service) lockLinked(ctx context.Context, tx db.Tx, ws, id uuid.UUID) (RequestRow, []uuid.UUID, error) {
	pre, err := s.store.LinkIssueIDs(ctx, tx, ws, id)
	if err != nil {
		return RequestRow{}, nil, err
	}
	if err = s.lockAllIssues(ctx, tx, ws, pre); err != nil {
		return RequestRow{}, nil, err
	}
	rows, err := s.store.RequestLock(ctx, tx, ws, []uuid.UUID{id})
	if err != nil || len(rows) != 1 {
		if err == nil {
			err = RequestNotFound()
		}
		return RequestRow{}, nil, err
	}
	now, err := s.store.LinkIssueIDs(ctx, tx, ws, id)
	if err != nil {
		return rows[0], nil, err
	}
	for _, i := range now {
		if !idsHave(pre, i) {
			return rows[0], nil, ErrLinksChanged
		}
	}
	return rows[0], sortIDs(now), nil
}

// DeleteRequest is deleteCustomerRequest (RULE-28): a soft delete that leaves the links as inactive rows (the rollup excludes deleted requests) and
// recomputes the demand of the linked issues in the same transaction.
func (s *Service) DeleteRequest(ctx context.Context, actor reqctx.Actor, id uuid.UUID) error {
	write := s.newID()
	return s.writeRetry(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		if err := s.mayAny(ctx, actor, AtomRequestDelete); err != nil {
			return err
		}
		if _, err := s.liveRequest(ctx, tx, actor, ws, id, AtomRequestDelete); err != nil {
			return err
		}
		r, issues, err := s.lockLinked(ctx, tx, ws, id)
		if err != nil {
			return err
		}
		if r.DeletedAt != nil {
			return RequestNotFound()
		}
		if err = s.requireOn(ctx, actor, AtomRequestDelete, r.CustomerID); err != nil {
			return err
		}
		if err = s.lockSupport(ctx, tx, ws, issues); err != nil {
			return err
		}
		if _, err = s.store.RequestSetDeleted(ctx, tx, ws, id, true); err != nil {
			return err
		}
		if _, err = s.recompute(ctx, tx, ws, issues); err != nil {
			return err
		}
		return emitAll(ctx, tx, evs(EventRequestDeleted(r.CustomerID, r.ID, write)))
	})
}

// RestoreRequest restores a request deleted at most 30 days ago (RULE-28): it relinks only issues that still exist (links to deleted issues are removed),
// re-checks both limits and recomputes. The catalogue has no restore event: customer_request.updated is emitted (gap recorded).
func (s *Service) RestoreRequest(ctx context.Context, actor reqctx.Actor, id uuid.UUID) (out Request, err error) {
	write := s.newID()
	err = s.writeRetry(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		if err := s.mayAny(ctx, actor, AtomRequestDelete); err != nil {
			return err
		}
		seen, err := s.store.RequestGet(ctx, tx, ws, id)
		if err != nil {
			return err
		}
		if err = s.requireOn(ctx, actor, AtomRequestDelete, seen.CustomerID); err != nil {
			return err
		}
		r, issues, err := s.lockLinked(ctx, tx, ws, id)
		if err != nil {
			return err
		}
		if r.DeletedAt == nil || clock.From(ctx).Now().Sub(*r.DeletedAt) > RestoreWindow {
			return RequestNotFound()
		}
		if err = s.lockSupport(ctx, tx, ws, issues); err != nil {
			return err
		}
		dropped, err := s.store.DropDeletedIssueLinks(ctx, tx, ws, id)
		if err != nil {
			return err
		}
		if err = s.restoreLimits(ctx, tx, ws, id, issues); err != nil {
			return err
		}
		saved, err := s.store.RequestSetDeleted(ctx, tx, ws, id, false)
		if err != nil {
			return err
		}
		if _, err = s.recompute(ctx, tx, ws, issues); err != nil {
			return err
		}
		_ = dropped
		if out, err = s.respondRequest(ctx, tx, actor, ws, saved); err != nil {
			return err
		}
		return emitAll(ctx, tx, evs(EventRequestWritten(evRequestUpdated, requestSnap(saved), write)))
	})
	return out, err
}

// restoreLimits re-checks both limits under the locks: the request's own links (50) and, per issue, the live requests of the issue (2000) plus this one.
func (s *Service) restoreLimits(ctx context.Context, tx db.Tx, ws, id uuid.UUID, issues []uuid.UUID) error {
	n, err := s.store.RequestLinkCount(ctx, tx, ws, id)
	if err != nil || n > MaxRequestIssues {
		if err == nil {
			err = RequestLinkLimit("id") // ACCEPTED owner-visible disclosure: a count threshold only (see service_requests_link.go), no row or customer is named
		}
		return err
	}
	for _, i := range issues {
		c, err := s.store.IssueRequestCount(ctx, tx, ws, i)
		if err != nil || c >= MaxIssueRequests {
			if err == nil {
				err = RequestLinkLimit("id")
			}
			return err
		}
	}
	return nil
}

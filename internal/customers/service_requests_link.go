package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/events"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// issueFor is the decision on an issue named by ref: a provider is required (none DENIES: the 404 of an invisible issue), the issue must be visible
// (central issue.read, uniform 404 for missing, deleted and out of scope) and the actor needs issue.update on its team (real authorizer, 403).
func (s *Service) issueFor(ctx context.Context, tx db.Tx, actor reqctx.Actor, ref string, id *uuid.UUID) (IssueInfo, error) {
	if s.opt.Issues == nil {
		return IssueInfo{}, IssueNotFound()
	}
	var info IssueInfo
	var ok bool
	var err error
	if id != nil {
		info, ok, err = s.opt.Issues.LockVisible(ctx, tx, actor, *id)
	} else {
		info, ok, err = s.opt.Issues.Visible(ctx, tx, actor, ref)
	}
	if err != nil {
		return info, err
	}
	if !ok {
		return IssueInfo{}, IssueNotFound()
	}
	d, err := s.authz.Can(ctx, actor, AtomIssueUpdate, authz.Scope{TeamID: info.TeamID})
	if err != nil {
		return info, err
	}
	if !d.Allow {
		return info, forbidden()
	}
	return info, nil
}

// lockedLink decides before any lock, takes the locks in the documented order (issue row FOR SHARE through the port, request row FOR UPDATE, support row
// FOR UPDATE) and decides again on the locked rows.
func (s *Service) lockedLink(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws, request uuid.UUID, ref string) (RequestRow, IssueInfo, error) {
	if err := s.mayAny(ctx, actor, AtomRequestLink); err != nil {
		return RequestRow{}, IssueInfo{}, err
	}
	if err := s.mayAny(ctx, actor, AtomIssueUpdate); err != nil {
		return RequestRow{}, IssueInfo{}, err
	}
	seen, err := s.liveRequest(ctx, tx, actor, ws, request, AtomRequestLink)
	if err != nil {
		return seen, IssueInfo{}, err
	}
	if ok, err := s.store.CustomerKeyShare(ctx, tx, ws, seen.CustomerID); err != nil || !ok { // customer KS before every issue/request/support lock (the link FK)
		if err == nil {
			err = RequestNotFound()
		}
		return seen, IssueInfo{}, err
	}
	pre, err := s.issueFor(ctx, tx, actor, ref, nil)
	if err != nil {
		return seen, pre, err
	}
	if s.afterRead != nil {
		s.afterRead()
	}
	info, err := s.issueFor(ctx, tx, actor, "", &pre.ID)
	if err != nil {
		return seen, info, err
	}
	rows, err := s.store.RequestLock(ctx, tx, ws, []uuid.UUID{request})
	if err != nil || len(rows) != 1 || rows[0].DeletedAt != nil {
		if err == nil {
			err = RequestNotFound()
		}
		return seen, info, err
	}
	if rows[0].CustomerID != seen.CustomerID { // a request never changes customer (RULE-23); re-validated under its lock
		return rows[0], info, RequestNotFound()
	}
	if err = s.requireOn(ctx, actor, AtomRequestLink, rows[0].CustomerID); err != nil {
		return rows[0], info, err
	}
	return rows[0], info, s.lockSupport(ctx, tx, ws, []uuid.UUID{info.ID})
}

// liveRequest reads a non-deleted request without a lock and decides atom on its customer (the identical 404 for missing, deleted, out of scope).
func (s *Service) liveRequest(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws, id uuid.UUID, atom string) (RequestRow, error) {
	r, err := s.store.RequestGet(ctx, tx, ws, id)
	if err != nil {
		return r, err
	}
	if r.DeletedAt != nil {
		return r, RequestNotFound()
	}
	return r, s.requireOn(ctx, actor, atom, r.CustomerID)
}

// LinkRequest is linkRequestToIssue (RULE-24): idempotent (a repeat is 200 with no event), at most 50 issues per request and 2000 requests per issue
// (422 link_limit), counted under the request and the issue support locks on a fresh snapshot.
func (s *Service) LinkRequest(ctx context.Context, actor reqctx.Actor, id uuid.UUID, ref string) (out LinkResult, err error) {
	if ref == "" || len(ref) > 255 {
		return out, fieldErr("issue_id", "invalid", "A uuid or an identifier.")
	}
	write := s.newID()
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		r, info, err := s.lockedLink(ctx, tx, actor, ws, id, ref)
		if err != nil {
			return err
		}
		evl, err := s.addLink(ctx, tx, actor, r, info.ID, write)
		if err != nil {
			return err
		}
		if out, err = s.demandView(ctx, tx, actor, ws, info.ID); err != nil {
			return err
		}
		return emitAll(ctx, tx, evl)
	})
	return out, err
}

// addLink writes the link and recomputes; it returns the event to emit (none for a duplicate). Events go last: audit.write must follow every domain statement.
func (s *Service) addLink(ctx context.Context, tx db.Tx, actor reqctx.Actor, r RequestRow, issue, write uuid.UUID) ([]events.Event, error) {
	have, err := s.store.LinkIssueIDs(ctx, tx, r.WorkspaceID, r.ID)
	if err != nil {
		return nil, err
	}
	if idsHave(have, issue) {
		return nil, nil
	}
	if n, err := s.store.RequestLinkCount(ctx, tx, r.WorkspaceID, r.ID); err != nil || n >= MaxRequestIssues {
		if err == nil {
			err = RequestLinkLimit("issue_id") // ACCEPTED owner-visible disclosure: the 2000 count includes requests of other customers, so a linker learns only that the issue is full (a count threshold; no row, request or customer is named), like scope_too_complex
		}
		return nil, err
	}
	if n, err := s.store.IssueRequestCount(ctx, tx, r.WorkspaceID, issue); err != nil || n >= MaxIssueRequests {
		if err == nil {
			err = RequestLinkLimit("issue_id")
		}
		return nil, err
	}
	if _, err = s.store.LinkInsert2(ctx, tx, r.WorkspaceID, r.ID, issue, r.CustomerID, actor.UserID); err != nil {
		return nil, err
	}
	if _, err = s.recompute(ctx, tx, r.WorkspaceID, []uuid.UUID{issue}); err != nil {
		return nil, err
	}
	d, err := s.store.DemandOf(ctx, tx, r.WorkspaceID, issue)
	if err != nil {
		return nil, err
	}
	return evs(EventRequestLinked(r.CustomerID, r.ID, issue, nil, d.Requests, write)), nil
}

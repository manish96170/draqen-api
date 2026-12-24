package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/events"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// CreateRequest is createCustomerRequest (RULE-23): customer_request.create on the customer; the optional issue_ids (at most 20) are linked in the same
// transaction under the link rules (issue.update on each team, visible issues, locks in the documented order).
func (s *Service) CreateRequest(ctx context.Context, actor reqctx.Actor, in RequestCreate) (out Request, err error) {
	body, err := normalizeRequestBody(in.Body)
	if err != nil {
		return out, err
	}
	refs, err := validateCreate(&in)
	if err != nil {
		return out, err
	}
	id, write := s.newID(), s.newID()
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		if err := s.mayAny(ctx, actor, AtomRequestCreate); err != nil {
			return err
		}
		row, err := s.store.Lookup(ctx, tx, ws, in.CustomerRef)
		if err != nil {
			return err
		}
		d, err := s.authz.Can(ctx, actor, AtomRequestCreate, rowScope(row.ID))
		if err = notFoundUnless(d, err); err != nil {
			return err
		}
		c, err := s.store.Get(ctx, tx, s.vis, actor, row.ID.String())
		if err != nil {
			return err
		}
		if err = s.RequireAcceptsNew(ctx, tx, ws, c.ID); err != nil { // RULE-4: customer row FOR SHARE, serialised with archive
			return err
		}
		if err = s.requireLinkGrant(ctx, actor, c.ID, len(refs)); err != nil {
			return err
		}
		if err = s.lockContact(ctx, tx, ws, c.ID, in.ContactID); err != nil { // contact KS before any issue row
			return err
		}
		infos, err := s.resolveIssues(ctx, tx, actor, refs)
		if err != nil {
			return err
		}
		r, err := s.insertRequest(ctx, tx, actor, in, body, c.ID, id)
		if err != nil {
			return err
		}
		evl, err := s.initialLinks(ctx, tx, actor, ws, r, infoIDs(infos), write)
		if err != nil {
			return err
		}
		if out, err = s.respondRequest(ctx, tx, actor, ws, r, true); err != nil {
			return err
		}
		return emitAll(ctx, tx, evl)
	})
	return out, err
}

// resolveIssues resolves and locks (FOR SHARE, ascending id, through the port) the issues a create names, with the decisions of a link.
func (s *Service) resolveIssues(ctx context.Context, tx db.Tx, actor reqctx.Actor, refs []string) ([]IssueInfo, error) {
	var ids []uuid.UUID
	for _, ref := range refs {
		i, err := s.issueFor(ctx, tx, actor, ref, nil)
		if err != nil {
			return nil, err
		}
		ids = append(ids, i.ID)
	}
	var out []IssueInfo
	for _, id := range sortIDs(ids) {
		i, err := s.issueFor(ctx, tx, actor, "", &id)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}

func infoIDs(in []IssueInfo) (ids []uuid.UUID) {
	for _, i := range in {
		ids = append(ids, i.ID)
	}
	return ids
}

// lockContact locks the contact of the customer FOR KEY SHARE (lock order: contact before request) and refuses one that is not the customer's (or was just
// deleted: the wait ends with no row) with a typed 422.
func (s *Service) lockContact(ctx context.Context, tx db.Tx, ws, customer uuid.UUID, contact *uuid.UUID) error {
	if contact == nil {
		return nil
	}
	ok, err := s.store.ContactLock(ctx, tx, ws, customer, *contact)
	if err == nil && !ok {
		err = fieldErr("contact_id", "invalid", "Not a contact of the customer.")
	}
	return err
}

func validateCreate(in *RequestCreate) ([]string, error) {
	if in.Source == "" {
		in.Source = "manual"
	}
	if err := checkRequestFields(in.Title, in.NeedsPriority, nil, in.Source); err != nil {
		return nil, err
	}
	if in.CustomerRef == "" || len(in.CustomerRef) > 255 {
		return nil, fieldErr("customer_id", "invalid", "A uuid or a slug.")
	}
	return parseIssueRefs(in.IssueIDs)
}

// insertRequest locks the contact (contact before request), then inserts the request.
func (s *Service) insertRequest(ctx context.Context, tx db.Tx, actor reqctx.Actor, in RequestCreate, body requestBody, customer, id uuid.UUID) (RequestRow, error) {
	return s.store.RequestInsert(ctx, tx, RequestRow{ID: id, WorkspaceID: actor.WorkspaceID, CustomerID: customer, ContactID: in.ContactID, Source: in.Source, SourceRef: in.SourceRef,
		Title: in.Title, BodyJSON: body.json, BodyText: body.text, NeedsPriority: in.NeedsPriority, CreatedByID: &actor.UserID})
}

// initialLinks locks the support rows of the issues named at create (ascending) and links them; it returns the created event first, then one linked event per issue.
func (s *Service) initialLinks(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, r RequestRow, ids []uuid.UUID, write uuid.UUID) ([]events.Event, error) {
	if err := s.lockSupport(ctx, tx, ws, ids); err != nil {
		return nil, err
	}
	evl := evs(EventRequestWritten(evRequestCreated, requestSnap(r), write))
	for _, i := range ids {
		more, err := s.addLink(ctx, tx, actor, r, i, write)
		if err != nil {
			return nil, err
		}
		evl = append(evl, more...)
	}
	return evl, nil
}

package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// UpdateRequest is updateCustomerRequest: customer_request.edit (own_only); customer_id is not patchable. expected_version mismatch is 409 with the
// current object projected exactly as GET would for the actor (a plain 409 when the actor may not read it).
func (s *Service) UpdateRequest(ctx context.Context, actor reqctx.Actor, in RequestUpdate) (out Request, err error) {
	var body *requestBody
	if in.Body != nil {
		b, err := normalizeRequestBody(in.Body)
		if err != nil {
			return out, err
		}
		body = &b
	}
	if err = checkRequestFields(in.Title.Val, in.NeedsPriority.Val, in.State, ""); err != nil {
		return out, err
	}
	write := s.newID()
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		if err := s.mayAny(ctx, actor, AtomRequestEdit); err != nil {
			return err
		}
		seen, err := s.store.RequestGet(ctx, tx, ws, in.ID)
		if err == nil && seen.DeletedAt != nil {
			err = RequestNotFound()
		}
		if err == nil {
			err = s.canEditRequest(ctx, actor, seen)
		}
		if err != nil {
			return err
		}
		if in.ContactID.Set { // lock order: the contact row (KEY SHARE) BEFORE the request row, like the contact deleter (contact, then the requests it nulls)
			if err = s.lockContact(ctx, tx, ws, seen.CustomerID, in.ContactID.Val); err != nil {
				return err
			}
		}
		rows, err := s.store.RequestLock(ctx, tx, ws, []uuid.UUID{seen.ID})
		if err != nil || len(rows) != 1 || rows[0].DeletedAt != nil {
			if err == nil {
				err = RequestNotFound()
			}
			return err
		}
		r := rows[0]
		if err = s.canEditRequest(ctx, actor, r); err != nil {
			return err
		}
		if in.ExpectedVersion != nil && *in.ExpectedVersion != r.Version {
			return s.requestConflict(ctx, tx, actor, ws, r.ID)
		}
		patchRequest(&r, in, body)
		saved, err := s.store.RequestSave(ctx, tx, r)
		if err != nil {
			return err
		}
		if out, err = s.respondRequest(ctx, tx, actor, ws, saved); err != nil {
			return err
		}
		return emitAll(ctx, tx, evs(EventRequestWritten(evRequestUpdated, requestSnap(saved), write)))
	})
	return out, err
}

func patchRequest(r *RequestRow, in RequestUpdate, body *requestBody) {
	if in.ContactID.Set {
		r.ContactID = in.ContactID.Val
	}
	if in.Title.Set {
		r.Title = in.Title.Val
	}
	if body != nil {
		r.BodyJSON, r.BodyText = body.json, body.text
	}
	if in.State != nil {
		r.State = *in.State
	}
	if in.NeedsPriority.Set {
		r.NeedsPriority = in.NeedsPriority.Val
	}
}

func (s *Service) requestConflict(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws, id uuid.UUID) error {
	v, err := s.readRequest(ctx, tx, actor, ws, id)
	var ae *apperr.Error
	if err != nil {
		if asAppErr(err, &ae) && (ae.Status == 403 || ae.Status == 404) {
			return VersionConflict(nil)
		}
		return err
	}
	return VersionConflict(v)
}

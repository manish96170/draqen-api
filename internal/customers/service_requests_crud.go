package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func requestSnap(r RequestRow) RequestSnap {
	var sn RequestSnap
	sn.ID, sn.CustomerID, sn.ContactID, sn.Source = r.ID, r.CustomerID, r.ContactID, r.Source
	sn.Body.Text = r.BodyText
	if r.CreatedByID != nil {
		sn.CreatedBy = *r.CreatedByID
	}
	return sn
}

func requestView(r RequestRow, linked []LinkedIssue) Request {
	if linked == nil {
		linked = []LinkedIssue{}
	}
	by := map[string]any{"type": r.CreatedByType, "id": r.CreatedByID}
	return Request{ID: r.ID, CustomerID: r.CustomerID, ContactID: r.ContactID, Source: r.Source, SourceRef: r.SourceRef, Title: r.Title,
		Body: NoteBody{JSON: envelope(r.BodyJSON), Text: r.BodyText}, State: r.State, NeedsPriority: r.NeedsPriority, LinkedIssues: linked,
		CreatedBy: by, CreatedAt: r.CreatedAt, Version: r.Version}
}

// GetRequest is getCustomerRequest: customer_request.read on the customer; missing, deleted and out of scope are the identical 404.
func (s *Service) GetRequest(ctx context.Context, actor reqctx.Actor, id uuid.UUID) (out Request, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		out, err = s.readRequest(ctx, tx, actor, ws, id)
		return err
	})
	return out, err
}

func (s *Service) readRequest(ctx context.Context, q db.Querier, actor reqctx.Actor, ws, id uuid.UUID) (Request, error) {
	if err := s.mayAny(ctx, actor, AtomRequestRead); err != nil {
		return Request{}, err
	}
	r, err := s.liveRequest(ctx, q, actor, ws, id, AtomRequestRead)
	if err != nil {
		return Request{}, err
	}
	li, err := s.store.LinkedIssues(ctx, q, s.vis, actor, ws, []uuid.UUID{id})
	return requestView(r, li[id]), err
}

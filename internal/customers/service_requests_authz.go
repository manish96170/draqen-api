package customers

import (
	"bytes"
	"context"
	"errors"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"slices"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// mayAny is the cheap deny of a request write or read: no grant at all for the atom is 403 before any row is read.
func (s *Service) mayAny(ctx context.Context, actor reqctx.Actor, atom string) error {
	var p authz.Plan
	var err error
	switch atom {
	case AtomRequestRead:
		p, err = s.authz.Plan(ctx, actor, AtomRequestRead)
	case AtomRequestCreate:
		p, err = s.authz.Plan(ctx, actor, AtomRequestCreate)
	case AtomRequestEdit:
		p, err = s.authz.Plan(ctx, actor, AtomRequestEdit)
	case AtomRequestDelete:
		p, err = s.authz.Plan(ctx, actor, AtomRequestDelete)
	case AtomRequestLink:
		p, err = s.authz.Plan(ctx, actor, AtomRequestLink)
	case AtomIssueUpdate:
		p, err = s.authz.Plan(ctx, actor, AtomIssueUpdate)
	default:
		return forbidden()
	}
	return denyAll(p, err)
}

// requireOn is the decision of an atom on a request's customer: no grant on that customer is the 404 of a missing request.
func (s *Service) requireOn(ctx context.Context, actor reqctx.Actor, atom string, customer uuid.UUID) error {
	var d authz.Decision
	var err error
	switch atom {
	case AtomRequestRead:
		d, err = s.authz.Can(ctx, actor, AtomRequestRead, rowScope(customer))
	case AtomRequestCreate:
		d, err = s.authz.Can(ctx, actor, AtomRequestCreate, rowScope(customer))
	case AtomRequestDelete:
		d, err = s.authz.Can(ctx, actor, AtomRequestDelete, rowScope(customer))
	case AtomRequestLink:
		d, err = s.authz.Can(ctx, actor, AtomRequestLink, rowScope(customer))
	default:
		return forbidden()
	}
	if err != nil {
		return err
	}
	if !d.Allow {
		return RequestNotFound()
	}
	return nil
}

// canEditRequest is customer_request.edit with own_only: the creator is both the creator and the only assignee (decided, never unknown), else 403.
func (s *Service) canEditRequest(ctx context.Context, actor reqctx.Actor, r RequestRow) error {
	author := uuid.Nil
	if r.CreatedByID != nil {
		author = *r.CreatedByID
	}
	d, err := s.authz.Can(ctx, actor, AtomRequestEdit, authz.Scope{CustomerID: r.CustomerID, Attrs: authz.Attrs{CreatorID: author, AssigneeIDs: []uuid.UUID{author}}})
	if err != nil {
		return err
	}
	if !d.Allow {
		return forbidden()
	}
	return nil
}

func sortIDs(ids []uuid.UUID) []uuid.UUID {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return slices.Compact(out)
}

func idsHave(set []uuid.UUID, id uuid.UUID) bool { return slices.Contains(set, id) }

func evs(e ...events.Event) []events.Event { return e }

func asAppErr(err error, target **apperr.Error) bool { return errors.As(err, target) }

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

// requireLinkGrant: creating a request WITH issue_ids links it, so customer_request.link (on the customer) is needed as well (RULE-24); 403 without it.
func (s *Service) requireLinkGrant(ctx context.Context, actor reqctx.Actor, customer uuid.UUID, links int) error {
	if links == 0 {
		return nil
	}
	d, err := s.authz.Can(ctx, actor, AtomRequestLink, rowScope(customer))
	if err != nil {
		return err
	}
	if !d.Allow {
		return forbidden()
	}
	return nil
}

// unrestricted is true only for a PROVABLY unrestricted plan of the atom: exactly one unconditional workspace allow, no deny group and no intersection (Plan.Trivial).
// Can with an empty scope is NOT enough: a workspace allow passes it although a customer-specific deny exists for some customer, so an aggregate over every customer
// (names, counts, revenue) could include a denied one. Aggregates therefore need this, never a per-scope Can.
func (s *Service) unrestricted(ctx context.Context, actor reqctx.Actor, atom string) (bool, error) {
	var p authz.Plan
	var err error
	switch atom {
	case AtomRequestRead:
		p, err = s.authz.Plan(ctx, actor, AtomRequestRead)
	case AtomFinancialRead:
		p, err = s.authz.Plan(ctx, actor, AtomFinancialRead)
	case AtomRead:
		p, err = s.authz.Plan(ctx, actor, AtomRead)
	default:
		return false, nil
	}
	if err != nil {
		return false, err
	}
	all, _ := p.Trivial()
	return all, nil
}

// canReadAll gates every aggregate read (top-requested, the per-issue demand): the request-read plan must be unrestricted, else 403.
func (s *Service) canReadAll(ctx context.Context, actor reqctx.Actor) error {
	ok, err := s.unrestricted(ctx, actor, AtomRequestRead)
	if err != nil {
		return err
	}
	if !ok {
		return forbidden()
	}
	return nil
}

// canReadAllCustomers gates a view that LISTS customers (id, name, tier): the customer.read plan must be unrestricted too, else 403.
func (s *Service) canReadAllCustomers(ctx context.Context, actor reqctx.Actor) error {
	ok, err := s.unrestricted(ctx, actor, AtomRead)
	if err != nil {
		return err
	}
	if !ok {
		return forbidden()
	}
	return nil
}

// canFinancialAggregate: revenue of an aggregate is returned only under an unrestricted customer.financial.read plan (else withheld like without the atom).
func (s *Service) canFinancialAggregate(ctx context.Context, actor reqctx.Actor) (bool, error) {
	return s.unrestricted(ctx, actor, AtomFinancialRead)
}

// respondRequest is the response of every writer: the full view only when the actor holds customer_request.read on the customer (the decision of GET),
// else the minimal view: id and version only (create also customer_id, which the creator named).
func (s *Service) respondRequest(ctx context.Context, q db.Querier, actor reqctx.Actor, ws uuid.UUID, r RequestRow, created ...bool) (Request, error) {
	ok, err := s.canReadRequest(ctx, actor, r.CustomerID)
	if err != nil {
		return Request{}, err
	}
	if !ok {
		return Request{ID: r.ID, CustomerID: r.CustomerID, Version: r.Version, minimal: true, minimalCustomer: len(created) > 0 && created[0]}, nil
	}
	li, err := s.store.LinkedIssues(ctx, q, s.vis, actor, ws, []uuid.UUID{r.ID})
	return requestView(r, li[r.ID]), err
}

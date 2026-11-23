package visibility

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// CustomerSettings is what module 05 supplies (additive, F00-U11): the visibility mode ("org" or "own"; anything else is "own") and the
// hide label with its children.
type CustomerSettings struct {
	Mode         string
	HideLabelIDs []uuid.UUID
}

// CustomerSource reads them for one workspace; a func type so that module 05 supplies it without a fake of its own.
type CustomerSource func(ctx context.Context, q db.Querier, ws uuid.UUID) (CustomerSettings, error)

type l2 struct {
	reg    *Registry
	filter CustomerFilter
	src    CustomerSource
}

// NewL2MemberType is the canonical L2 provider: internal members pass; customers and guests get the arm of the entity (01 4.4). A nil
// filter or source makes customer reads fail with ErrLayerMissing, never a wider predicate.
func NewL2MemberType(reg *Registry, f CustomerFilter, s CustomerSource) LayerProvider {
	return l2{orDefault(reg), f, s}
}

func (l2) Layer() Layer         { return L2MemberType }
func (l l2) Entities() []Entity { return l.reg.Entities() }

func (l l2) Fragment(ctx context.Context, q db.Querier, req Request, snap *authz.ActorSnapshot) (sqlb.Fragment, Meta, error) {
	sh, err := sharedFrom(ctx)
	if err != nil {
		return nil, Meta{}, err
	}
	switch snap.MemberType {
	case "internal":
		return nil, Meta{Trivial: true}, nil
	case "customer", "guest":
	default:
		return lit("FALSE"), Meta{}, nil
	}
	al, cust := req.Alias, snap.CustomerID
	switch sh.spec.L2 {
	case L2Self:
		if snap.MemberType != "customer" || cust == uuid.Nil {
			return lit("FALSE"), Meta{}, nil
		}
		c := cust.String()
		return frag(func(b *sqlb.Builder) string { return al + ".id = " + b.Arg(c) + "::uuid" }), Meta{}, nil
	case L2Issue, L2Comment:
		arm, err := l.arm(ctx, q, sh, snap, al)
		return arm, Meta{}, err
	}
	return lit("FALSE"), Meta{}, nil
}

func (l l2) arm(ctx context.Context, q db.Querier, sh *shared, snap *authz.ActorSnapshot, al string) (sqlb.Fragment, error) {
	is, ok := l.reg.Get("issue")
	guest := snap.MemberType == "guest"
	if !ok || isNil(l.src) || (!guest && isNil(l.filter)) {
		return nil, ErrLayerMissing
	}
	// The hide label always wins over a share (01 4.4), so a guest needs the workspace settings too: without them the read fails.
	set, err := l.src(ctx, q, snap.WorkspaceID)
	if err != nil {
		return nil, err
	}
	var filter sqlb.Fragment
	if !guest {
		if filter, err = l.filter.Fragment(ctx, q, snap.CustomerID, "x"); err != nil {
			return nil, err
		}
	}
	ids := issueIDs(snap, set, filter, is.Table, guest, sh.clk.Now())
	if sh.spec.L2 == L2Comment {
		return frag(func(b *sqlb.Builder) string {
			return al + "." + sh.spec.VisCol + " = 'external' AND " + al + "." + sh.spec.IssueFK + " IN (" + ids(b) + ")"
		}), nil
	}
	return frag(func(b *sqlb.Builder) string { return al + ".id IN (" + ids(b) + ")" }), nil
}

// issueIDs is the two-branch UNION of 01 4.4 (S8) as an id subquery: the mode branch (customers, mode org or own, the filter and the hide
// label) and the explicit share branch (the hide label always wins). A guest has the share branch only. The keyset and LIMIT of the
// spec's SELECT belong to the caller's query, not to a predicate. Arguments are numbered in text order.
func issueIDs(s *authz.ActorSnapshot, set CustomerSettings, filter sqlb.Fragment, issues string, guest bool, now time.Time) func(b *sqlb.Builder) string {
	ws, uid, cust, hide := s.WorkspaceID.String(), s.UserID.String(), s.CustomerID, uuidStrings(set.HideLabelIDs)
	return func(b *sqlb.Builder) string {
		var sb strings.Builder
		notHidden := func() {
			if len(hide) > 0 {
				sb.WriteString(" AND NOT EXISTS (SELECT 1 FROM issue_labels il WHERE il.workspace_id = " + b.Arg(ws) + "::uuid AND il.issue_id = x.id AND il.label_id = ANY(" + b.Arg(hide) + "::uuid[]))")
			}
		}
		if !guest {
			sb.WriteString("SELECT x.id FROM " + issues + " x WHERE x.workspace_id = " + b.Arg(ws) + "::uuid AND x.deleted_at IS NULL AND x.archived_at IS NULL AND x.visibility = 'customer_shared' AND (")
			if set.Mode == "org" && cust != uuid.Nil {
				sb.WriteString("x.customer_id = " + b.Arg(cust.String()) + "::uuid")
			} else {
				sb.WriteString("x.reporter_id = " + b.Arg(uid) + "::uuid")
			}
			sb.WriteString(")")
			if f := filter.Write(b); f != "" {
				sb.WriteString(" AND (" + f + ")")
			}
			notHidden()
			sb.WriteString(" UNION ")
		}
		sb.WriteString("SELECT x.id FROM issue_shares s JOIN " + issues + " x ON x.workspace_id = s.workspace_id AND x.id = s.issue_id WHERE s.workspace_id = " +
			b.Arg(ws) + "::uuid AND (s.user_id = " + b.Arg(uid) + "::uuid")
		if cust != uuid.Nil && !guest {
			sb.WriteString(" OR s.customer_id = " + b.Arg(cust.String()) + "::uuid")
		}
		sb.WriteString(") AND s.revoked_at IS NULL AND (s.expires_at IS NULL OR s.expires_at > " + b.Arg(now) + "::timestamptz) AND x.deleted_at IS NULL AND x.archived_at IS NULL")
		notHidden()
		return sb.String()
	}
}

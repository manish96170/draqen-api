package authz

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ErrNoAuditor: an atom with audit level security was denied and Deps.Auditor is nil; the decision stays a deny and the call fails loudly.
var ErrNoAuditor = errors.New("authz: denied security atom cannot be audited, Deps.Auditor is nil")

// Auditor writes the audit row of a denied check of an atom with audit level security (F00 2.2, 01 4.2). Additive, no spec for the Go
// type (owner question); the row is written in its own short transaction, never in the caller's (which usually rolls back).
type Auditor interface {
	AuditDenied(ctx context.Context, actor reqctx.Actor, row events.AuditRow) error
}

type dbAuditor struct{ db db.DB }

// NewDBAuditor writes through events.Unit.AuditOnly in a separate short transaction of the actor's workspace.
func NewDBAuditor(d db.DB) Auditor { return dbAuditor{d} }

func (a dbAuditor) AuditDenied(ctx context.Context, actor reqctx.Actor, row events.AuditRow) error {
	return a.db.WithTx(ctx, db.TxOptions{Workspace: actor.WorkspaceID}, func(c context.Context, tx db.Tx) error {
		return events.Begin(c, tx, events.UnitOpts{Workspace: actor.WorkspaceID}).AuditOnly(c, row)
	})
}

func (e *engine) auditDenied(ctx context.Context, actor reqctx.Actor, r *run, d Decision) error {
	if r == nil || r.info.Audit != "security" || r.condDenied || actor.IsSystem() {
		return nil
	}
	if e.d.Auditor == nil {
		return ErrNoAuditor
	}
	row := events.AuditRow{
		Action: "authz.denied", Outcome: "denied", Level: "security",
		Target: events.EntityRef{Type: "permission_atom", Key: r.atom},
		Details: map[string]any{"atom": r.atom, "reason": d.Reason, "steps": append([]string(nil), r.steps...), "feature": d.Feature,
			"setting": d.Setting, "matched": len(d.Matched), "user_id": actor.UserID.String(), "member_type": string(actor.MemberType)},
	}
	return e.d.Auditor.AuditDenied(ctx, actor, row)
}

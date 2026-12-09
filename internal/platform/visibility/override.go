package visibility

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// humanSession is the credential ceiling of S1: only an interactive human session holds the override. Every machine credential (API key,
// OAuth, app user, share link), every non-user actor (rule, loop, sync, ...) and every view-as or run-as request is refused.
func humanSession(a reqctx.Actor) bool {
	return a.ActorType == "user" && (a.Credential.Kind == "" || a.Credential.Kind == "session") && a.ViewAsID == uuid.Nil &&
		(a.OnBehalfOf == uuid.Nil || a.OnBehalfOf == a.UserID)
}

// LevelOverride is $level_override of L1b: true only for an internal member that holds security.level.override while the workspace
// setting security.admins_see_all is true. Any error, a missing setting or a value that is not a JSON true is false (fail closed).
// With the setting off only an Owner keeps it, and only when the engine says so (Decision.OwnerException, F00-U90 and U92); a catalogue
// without the conditional gate or a snapshot without the owner flag leaves the override off.
func LevelOverride(ctx context.Context, a authz.Authorizer, st settings.Service, q db.Querier, actor reqctx.Actor) (bool, error) {
	if isNil(a) || isNil(st) || actor.MemberType != "internal" || actor.IsSystem() || !humanSession(actor) {
		return false, nil
	}
	d, err := a.Can(ctx, actor, "security.level.override", authz.Scope{})
	if err != nil || !d.Allow {
		return false, err
	}
	if d.OwnerException {
		return true, nil
	}
	r, err := st.Resolve(ctx, q, actor.WorkspaceID, "security.admins_see_all", settings.Context{UserID: actor.UserID})
	if err != nil {
		return false, err
	}
	var on bool
	if json.Unmarshal(r.Value, &on) != nil {
		return false, nil
	}
	return on, nil
}

// OverrideSink writes the security.override_used audit row (events.Unit.AuditOnly in the caller's module wiring). It must write inside the
// caller's transaction, so that a rolled-back read leaves no audit behind and no memory of one.
type OverrideSink func(ctx context.Context, actor reqctx.Actor, level, issue uuid.UUID) error

// OverrideAuditor audits every issue admitted only through the override (S1: one security.override_used per issue, for every holder). It
// remembers nothing, so a rollback after the sink succeeded cannot suppress a later committed audit.
type OverrideAuditor struct{ sink OverrideSink }

func NewOverrideAuditor(sink OverrideSink) *OverrideAuditor { return &OverrideAuditor{sink} }

// Record must be called for every row admitted only through the override. A non-nil error means the use is unaudited and the caller must
// not return the row.
func (o *OverrideAuditor) Record(ctx context.Context, actor reqctx.Actor, level, issue uuid.UUID) error {
	if o == nil || isNil(o.sink) || issue == uuid.Nil {
		return ErrBadDeps
	}
	return o.sink(ctx, actor, level, issue)
}

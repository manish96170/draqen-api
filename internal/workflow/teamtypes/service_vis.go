package teamtypes

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Visibility is the status visibility service (status_visibility, F06 3.7). Writes are immediate: rows, config.Bump(workflow) (the engine
// caches hidden rows per workflow epoch) and status.visibility_changed in one transaction.
type Visibility struct {
	authz authz.Authorizer
	store VisStore
	emit  Emitter
	bump  Bumper
}

func NewVisibility(a authz.Authorizer, s VisStore, e Emitter, b Bumper) (*Visibility, error) {
	if a == nil || s == nil || e == nil || b == nil {
		return nil, ErrBadDeps
	}
	return &Visibility{authz: a, store: s, emit: e, bump: b}, nil
}

// internalOnly: the rows say which roles and groups a status is hidden from, which a customer or guest must not learn. A caller that is
// not internal (or whose member type is unknown) gets the 404 of an absent status, never the rows.
func internalOnly(actor reqctx.Actor) error {
	if actor.MemberType != "internal" {
		return apperr.NotFound("status")
	}
	return nil
}

// Read is getStatusVisibility: needs workflow.read on the team and an internal member.
func (v *Visibility) Read(ctx context.Context, q db.Querier, actor reqctx.Actor, team, status uuid.UUID) (HiddenView, error) {
	if err := v.authz.Require(ctx, actor, AtomRead, authz.Scope{TeamID: team}, true); err != nil {
		return HiddenView{}, err
	}
	if err := internalOnly(actor); err != nil {
		return HiddenView{}, err
	}
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return HiddenView{}, err
	}
	if err = v.live(ctx, q, ws, team, status); err != nil {
		return HiddenView{}, err
	}
	rows, err := v.store.Hidden(ctx, q, ws, team, status)
	return HiddenView{TeamID: team, HiddenFor: orEmpty(rows)}, err
}

// Replace is putStatusVisibility: replaces the subjects the status is hidden from in the team. Needs workflow.status.visibility.manage on the team.
func (v *Visibility) Replace(ctx context.Context, tx db.Tx, actor reqctx.Actor, team, status uuid.UUID, in []HiddenFor) (HiddenView, error) {
	if err := v.authz.Require(ctx, actor, AtomVisibility, authz.Scope{TeamID: team}, true); err != nil {
		return HiddenView{}, err
	}
	if err := internalOnly(actor); err != nil {
		return HiddenView{}, err
	}
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return HiddenView{}, err
	}
	rows, err := normalize(in)
	if err != nil {
		return HiddenView{}, err
	}
	epoch, err := v.bump.Bump(ctx, tx, ws) // lock-order step 1 first: the engine caches hidden rows per workflow epoch
	if err != nil {
		return HiddenView{}, err
	}
	if err = v.live(ctx, tx, ws, team, status); err != nil {
		return HiddenView{}, err
	}
	if err = v.store.Replace(ctx, tx, ws, team, status, rows); err != nil {
		return HiddenView{}, err
	}
	ent := events.EntityRef{Type: "status", ID: status}
	err = v.emit.Emit(ctx, tx, events.Event{
		Type: "status.visibility_changed", Entity: ent, Scope: events.Scope{TeamID: team},
		Payload:        map[string]any{"v": 1, "status_id": status, "team_id": team, "hidden_for": rows},
		IdempotencyKey: events.IKVersion(status, int(epoch)),
		Audit:          &events.AuditRow{Action: "status.visibility_changed", Outcome: "success", Level: "log", Target: ent},
	})
	return HiddenView{TeamID: team, HiddenFor: rows}, err
}

func (v *Visibility) live(ctx context.Context, q db.Querier, ws, team, status uuid.UUID) error {
	ok, err := v.store.TeamLive(ctx, q, ws, team)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound("team")
	}
	if ok, err = v.store.StatusLive(ctx, q, ws, status); err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound("status")
	}
	return nil
}

func orEmpty(r []HiddenFor) []HiddenFor {
	if r == nil {
		return []HiddenFor{}
	}
	return r
}

// normalize validates the subjects (exactly the id the type names), drops duplicates and sorts them so the stored set and the answer are stable.
func normalize(in []HiddenFor) ([]HiddenFor, error) {
	seen := map[HiddenFor2]bool{}
	out := make([]HiddenFor, 0, len(in))
	for i, h := range in {
		if err := checkSubject(i, h); err != nil {
			return nil, err
		}
		if k := key(h); !seen[k] {
			seen[k] = true
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return key(out[i]).String() < key(out[j]).String() })
	return out, nil
}

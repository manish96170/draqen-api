package authz

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// epochs: the pair of the transaction in ctx for the actor it ran for, SnapshotLoader.Epochs through TxInfo.Q for any other member.
// A transaction that can write may hold uncommitted access changes (before their epoch bump, or after it with the pair of its start), and a handle that is
// not provably a transaction may hide one: nothing it loads may enter a shared cache and no shared entry may answer it, so it works with the zero pair,
// "not loaded", which no cache stores or serves (F00-U66).
func (r *run) epochs() (reqctx.Epochs, error) {
	if !r.ti.Cacheable() {
		return reqctx.Epochs{}, nil
	}
	if r.actor.UserID == r.ti.User {
		return r.ti.Epochs, nil
	}
	return r.e.d.Snapshots.Epochs(r.ctx, r.ti.Q, r.actor.WorkspaceID, r.actor.UserID)
}

func (r *run) load() error {
	ep, err := r.epochs()
	if err != nil {
		return err
	}
	return r.loadAt(ep)
}

func (r *run) loadAt(ep reqctx.Epochs) error {
	var err error
	r.ws, err = r.e.workspace(r, r.actor.WorkspaceID, ep)
	if err != nil {
		return err
	}
	r.as, err = r.e.actorSnap(r, ep)
	return err
}

func (e *engine) workspace(r *run, ws uuid.UUID, ep reqctx.Epochs) (*wsIndex, error) {
	now := e.d.Clock.Now()
	k := wsKey{ws, ep.Roles}
	if ep.Roles != 0 {
		if x, ok := get(e.c, e.c.ws, k, now); ok {
			return x, nil
		}
	}
	g := e.c.gens(ws, uuid.Nil)
	s, err := e.d.Snapshots.Workspace(r.ctx, r.ti.Q, ws)
	if err != nil {
		return nil, err
	}
	if s == nil || s.WorkspaceID != ws {
		return nil, ErrBadSnapshot
	}
	x := buildIndex(s)
	if ep.Roles != 0 && s.RolesEpoch == ep.Roles {
		put(e.c, e.c.ws, maxWorkspaces, g, ws, uuid.Nil, k, x, now)
	}
	return x, nil
}

func cloneActor(s *ActorSnapshot) *ActorSnapshot {
	c := *s
	if s.ExpiresAt != nil {
		t := *s.ExpiresAt
		c.ExpiresAt = &t
	}
	c.Assignments = make([]Assignment, len(s.Assignments))
	for i, a := range s.Assignments {
		if a.ExpiresAt != nil {
			t := *a.ExpiresAt
			a.ExpiresAt = &t
		}
		c.Assignments[i] = a
	}
	c.GroupIDs = append([]uuid.UUID(nil), s.GroupIDs...)
	return &c
}

func (e *engine) actorSnap(r *run, ep reqctx.Epochs) (*ActorSnapshot, error) {
	ws, user := r.actor.WorkspaceID, r.actor.UserID
	now := e.d.Clock.Now()
	k := actorKey{ws, user, ep}
	cacheable := ep.Roles != 0 && ep.Subject != 0
	if cacheable {
		if x, ok := get(e.c, e.c.actors, k, now); ok {
			return x, nil
		}
	}
	g := e.c.gens(ws, user)
	s, err := e.d.Snapshots.Actor(r.ctx, r.ti.Q, ws, user)
	if err != nil {
		return nil, err
	}
	if s == nil || s.WorkspaceID != ws || s.UserID != user || s.MemberType == "" {
		return nil, ErrBadSnapshot
	}
	c := cloneActor(s)
	if cacheable && s.Epochs == ep {
		put(e.c, e.c.actors, maxActors, g, ws, user, k, c, now)
	}
	return c, nil
}

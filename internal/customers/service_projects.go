package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ListProjects is listCustomerProjects: the projects linked to the customer that the actor can read (project.read), newest link first. It needs
// customer.read on the customer (the identical 404 for a missing, deleted or invisible one).
func (s *Service) ListProjects(ctx context.Context, actor reqctx.Actor, ref string) (out ProjectList, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if ref == "" || len(ref) > 255 {
		return out, fieldErr("customer_id", "invalid", "A uuid or a slug.")
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		c, err := s.store.Get(ctx, tx, s.vis, actor, ref)
		if err != nil {
			return err
		}
		out.Nodes, err = s.store.LinkList(ctx, tx, s.vis, actor, ws, c.ID)
		return err
	})
	return out, err
}

// lockedEditCustomer is the decision of an edit (customer.edit on the customer) with the row lock: scope first on a non-locking read (404 outside it),
// then the lock, then the decision again on the locked row.
func (s *Service) lockedEditCustomer(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, ref string) (Customer, error) {
	if err := s.mayEditAny(ctx, actor); err != nil {
		return Customer{}, err
	}
	seen, err := s.authorize(ctx, tx, actor, ws, ref)
	if err != nil {
		return seen, err
	}
	if s.afterRead != nil {
		s.afterRead()
	}
	locked, err := s.store.GetForUpdate(ctx, tx, ws, seen.ID.String())
	if err != nil {
		return locked, err
	}
	again, err := s.authorize(ctx, tx, actor, ws, ref)
	if err != nil {
		return again, err
	}
	if again.ID != locked.ID {
		return locked, NotFound()
	}
	if locked.MergedInto != nil {
		return locked, Merged()
	}
	return locked, nil
}

// LinkProject is linkCustomerProject: customer.edit on the customer and project.read on the project (a project that is missing, deleted or unreadable is
// the identical 404). A link that exists is 409. The event names the customer and the project, never a list of customers.
func (s *Service) LinkProject(ctx context.Context, actor reqctx.Actor, in LinkInput) (out ProjectLink, err error) {
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		c, err := s.lockedEditCustomer(ctx, tx, actor, ws, in.Ref)
		if err != nil {
			return err
		}
		p, err := s.store.ProjectVisible(ctx, tx, s.vis, actor, in.ProjectID)
		if err != nil {
			return err
		}
		at, ok, err := s.store.LinkInsert(ctx, tx, ws, s.newID(), c.ID, p.ProjectID, actor.UserID)
		if err != nil {
			return err
		}
		if !ok {
			return ProjectAlreadyLinked() // an existing link is 409 even at the limit
		}
		// The limit is checked after the insert, under the customer lock: the error rolls the insert back. Any future project restore must check the
		// customer's live link count the same way (project_link_limit), because a restored project brings its link back.
		if n, err := s.store.LinkCount(ctx, tx, ws, c.ID); err != nil || n > MaxLinkedProjects {
			if err == nil {
				err = LinkLimit()
			}
			return err
		}
		p.LinkedAt, out = at, p
		return emitLink(ctx, tx, evProjectLinked, "create", c, p.ProjectID)
	})
	return out, err
}

// UnlinkProject is unlinkCustomerProject: customer.edit on the customer. A project that is not linked is 404.
func (s *Service) UnlinkProject(ctx context.Context, actor reqctx.Actor, ref string, project uuid.UUID) error {
	return s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		c, err := s.lockedEditCustomer(ctx, tx, actor, ws, ref)
		if err != nil {
			return err
		}
		// OWNER: contract/customers.yaml lists only customer.edit for unlink. project.read is required here as well, with the identical 404 for an
		// unreadable and a not-linked project, so an editor cannot probe or remove a link to a project they cannot read (the stricter, no-oracle choice).
		if _, err = s.store.ProjectVisible(ctx, tx, s.vis, actor, project); err != nil {
			return err
		}
		ok, err := s.store.LinkDelete(ctx, tx, ws, c.ID, project)
		if err != nil {
			return err
		}
		if !ok {
			return ProjectNotFound()
		}
		return emitLink(ctx, tx, evProjectUnlink, "update", c, project)
	})
}

// emitLink stages the event and two `log` audit rows: one targets the customer (with the event) and one the project, so the two rows together name the
// relationship that changed (the audit metadata admits no project id and a row has one target).
func emitLink(ctx context.Context, tx db.Tx, typ, action string, c Customer, project uuid.UUID) error {
	ent := events.EntityRef{Type: EntityType, ID: c.ID, Key: c.Slug}
	row := func(t events.EntityRef) *events.AuditRow {
		return &events.AuditRow{Action: typ, Outcome: "success", Level: "log", Target: t, Details: map[string]any{"category": "data"}}
	}
	err := events.From(tx).Emit(ctx, events.Event{Type: typ, Entity: ent, Payload: map[string]any{"v": 1, "customer_id": c.ID, "project_id": project},
		Audit: row(ent), Visibility: "internal", Audience: events.Audience{Internal: true}, Scope: events.Scope{CustomerID: c.ID, ProjectID: project},
		IdempotencyKey: c.ID.String() + ":" + project.String() + ":" + events.IKSync(0, 1),
		Change:         &events.ChangeSpec{EntityType: EntityType, Action: action, Channels: []string{"ws"}}})
	if err != nil {
		return err
	}
	return events.From(tx).AuditOnly(ctx, *row(events.EntityRef{Type: "project", ID: project}))
}

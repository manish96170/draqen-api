package publish

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/validate"
)

// DomainDeps are the collaborators of the plug-in; every one is mandatory (a missing one fails closed at construction, not at publish).
type DomainDeps struct {
	Store        Store
	SLA          SLAApplier
	Recompute    Recompute
	Modes        Modes
	Gates        validate.GateChecker
	Entitlements entitlements.Service
}

// Domain is the config.Domain "workflow" (F00 2.2): Snapshot reads the live workflow as a draft document, Validate runs validate.Run with the
// facts read from the database, Apply writes the plan in the publish transaction.
type Domain struct{ DomainDeps }

var _ config.Domain = (*Domain)(nil)

func NewDomain(d DomainDeps) (*Domain, error) {
	if d.Store == nil || d.SLA == nil || d.Recompute == nil || d.Modes == nil || d.Gates == nil || d.Entitlements == nil {
		return nil, fmt.Errorf("%w: store, SLA, recompute, modes, gates and entitlements are required", ErrBadDeps)
	}
	return &Domain{d}, nil
}

func (*Domain) Name() string { return DomainName }

// EntitlementKey: staging a workflow draft needs the plan feature; DirectPublish (plans without it) does not ask.
func (*Domain) EntitlementKey() string { return "draft_publish" }

// live reads the live document of the workflow with the SLA pause toggles of module 05; a workflow of another workspace is not found.
func (d *Domain) live(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (draft.Doc, LiveInfo, error) {
	doc, info, err := d.Store.Live(ctx, q, ws, wf)
	if err != nil {
		return draft.Doc{}, info, err
	}
	if !info.Found {
		return draft.Doc{}, info, apperr.NotFound("workflow")
	}
	ids := make([]uuid.UUID, 0, len(doc.Statuses))
	for _, s := range doc.Statuses {
		ids = append(ids, s.ID)
	}
	paused, err := d.SLA.Paused(ctx, q, ws, ids)
	if err != nil {
		return draft.Doc{}, info, fmt.Errorf("publish: read SLA pauses: %w", err)
	}
	for _, id := range ids {
		if paused[id] {
			doc.SLAPauseIDs = append(doc.SLAPauseIDs, id)
		}
	}
	return doc, info, nil
}

// Snapshot is deterministic (draft.Encode sorts by sort key then id).
func (d *Domain) Snapshot(ctx context.Context, q db.Querier, ws uuid.UUID, s config.Subject) (json.RawMessage, error) {
	doc, _, err := d.live(ctx, q, ws, s.ID)
	if err != nil {
		return nil, err
	}
	return draft.Encode(doc)
}

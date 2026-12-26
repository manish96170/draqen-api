// Package slaadapter is the lane C side of the SLA pause write-through (F06-16, RULE-7): it satisfies publish.SLAApplier over a narrow Port
// that the SLA module (F15) implements. It opens no transaction, reads no authorization state and touches no SQL; it only decides whether the
// workspace is entitled to `sla` and whether a toggle really changed.
package slaadapter

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

// Entitlement is the plan feature that gates the write-through.
const Entitlement = "sla"

// SourceEditor is the sla_pause_rules.source value sent to the port: the schema allows workflow_editor, blueprint and policy only.
const SourceEditor = "workflow_editor"

// readChunk bounds the number of status ids sent to the port in one read.
const readChunk = 500

var (
	// ErrBadDeps is the constructor error for a missing mandatory dependency.
	ErrBadDeps = errors.New("slaadapter: port and entitlements are required")
	// ErrNoWorkspace means the context carries no workspace, so the write cannot be scoped to a tenant.
	ErrNoWorkspace = errors.New("slaadapter: no workspace in context")
	// ErrBadChange means a pause change is malformed (nil status, empty source or unsupported kind).
	ErrBadChange = errors.New("slaadapter: invalid pause change")
)

// Port is what the adapter needs from module 05 (F15 sla.SetStatusPause and the pause rules read). Both methods run on the caller's
// transaction or querier; SetStatusPause returns the number of open issue clocks it touched.
type Port interface {
	SetStatusPause(ctx context.Context, tx db.Tx, statusID uuid.UUID, appliesTo, reasonKey string, enabled bool, source string) (affectedOpen int, err error)
	PausedStatuses(ctx context.Context, q db.Querier, ws uuid.UUID, statusIDs []uuid.UUID) (map[uuid.UUID]bool, error)
}

// Adapter implements publish.SLAApplier.
type Adapter struct {
	port Port
	ents entitlements.Service
}

var _ publish.SLAApplier = (*Adapter)(nil)

// New builds the adapter; both dependencies are mandatory.
func New(p Port, e entitlements.Service) (*Adapter, error) {
	if isNil(p) || isNil(e) {
		return nil, ErrBadDeps
	}
	return &Adapter{port: p, ents: e}, nil
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	switch p := v.(type) {
	case Port:
		return isNilPtr(p)
	case entitlements.Service:
		return isNilPtr(p)
	}
	return false
}

// entitled is false only when the workspace lacks `sla`; a failed lookup is an error, so the publish fails and rolls back.
func (a *Adapter) entitled(ctx context.Context, ws uuid.UUID) (bool, error) {
	err := a.ents.Check(ctx, ws, Entitlement)
	if err == nil {
		return true, nil
	}
	var req *entitlements.RequiredError
	if errors.As(err, &req) {
		return false, nil
	}
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Code == apperr.CodeEntitlementRequired {
		return false, nil
	}
	return false, fmt.Errorf("slaadapter: entitlement lookup: %w", err)
}

func workspace(ctx context.Context) (uuid.UUID, error) {
	a, ok := reqctx.ActorFrom(ctx)
	if !ok || a.WorkspaceID == uuid.Nil {
		return uuid.Nil, ErrNoWorkspace
	}
	return a.WorkspaceID, nil
}

// Paused reads the current toggles for the given statuses; without the entitlement nothing is paused and the port is not called.
func (a *Adapter) Paused(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	ok, err := a.entitled(ctx, ws)
	if err != nil || !ok {
		return out, err
	}
	for start := 0; start < len(ids); start += readChunk {
		end := min(start+readChunk, len(ids))
		m, err := a.port.PausedStatuses(ctx, q, ws, ids[start:end])
		if err != nil {
			return nil, fmt.Errorf("slaadapter: read pauses: %w", err)
		}
		for id, on := range m {
			if on {
				out[id] = true
			}
		}
	}
	return out, nil
}

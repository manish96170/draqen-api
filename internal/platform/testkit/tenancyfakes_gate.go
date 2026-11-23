package testkit

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/admission"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

var killSwitch = map[admission.Kind]string{
	admission.KindAPIWrite: "api_writes", admission.KindWebhookOut: "webhooks_out", admission.KindEmailOut: "email_out",
	admission.KindImport: "imports", admission.KindExport: "exports", admission.KindAI: "ai",
}

// Gate enforces kill switches, the status table of multi-company-deployment.md 4.5 and Limits.MaxConcurrency (0 = unlimited) per workspace; no clock, no token bucket.
type Gate struct {
	mu       sync.Mutex
	inflight map[uuid.UUID]int
}

func (g *Gate) Enter(_ context.Context, p tenancy.Placement, k admission.Kind) (func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := statusGate(p.Status, k); err != nil {
		return nil, err
	}
	if p.Limits.KillSwitches[killSwitch[k]] {
		return nil, tenancy.ErrTenantReadOnly
	}
	if g.inflight == nil {
		g.inflight = map[uuid.UUID]int{}
	}
	if m := p.Limits.MaxConcurrency; m > 0 && g.inflight[p.WorkspaceID] >= m {
		return nil, tenancy.ErrTenantBusy
	}
	g.inflight[p.WorkspaceID]++
	var once sync.Once
	return func() { once.Do(func() { g.mu.Lock(); g.inflight[p.WorkspaceID]--; g.mu.Unlock() }) }, nil
}

// InFlight reports the admitted, unreleased calls of a workspace.
func (g *Gate) InFlight(ws uuid.UUID) int { g.mu.Lock(); defer g.mu.Unlock(); return g.inflight[ws] }

// statusGate models 4.5: provisioning, deleted and failed hide the tenant; read_only allows reads and export only; moving blocks writes
// (retryable); suspended and pending_deletion refuse everything because owner billing/export exceptions need an actor the kind cannot express
// (the real gate, U47, takes that from the request); active and exporting admit all kinds.
func statusGate(s tenancy.Status, k admission.Kind) error {
	switch s {
	case tenancy.StatusActive, tenancy.StatusExporting:
		return nil
	case tenancy.StatusReadOnly:
		if k == admission.KindAPIRead || k == admission.KindExport {
			return nil
		}
		return tenancy.ErrTenantReadOnly
	case tenancy.StatusMoving:
		if k == admission.KindAPIRead {
			return nil
		}
		return tenancy.ErrTenantBusy
	case tenancy.StatusSuspended, tenancy.StatusPendingDeletion:
		return tenancy.ErrTenantReadOnly
	}
	return tenancy.ErrUnknownTenant
}

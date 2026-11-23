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

// Gate enforces kill switches, read_only and Limits.MaxConcurrency (0 = unlimited) per workspace; no clock, no token bucket.
type Gate struct {
	mu       sync.Mutex
	inflight map[uuid.UUID]int
}

func (g *Gate) Enter(_ context.Context, p tenancy.Placement, k admission.Kind) (func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if p.Limits.KillSwitches[killSwitch[k]] || (p.Status == tenancy.StatusReadOnly && k != admission.KindAPIRead) {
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

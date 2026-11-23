package testkit

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/authz/authzerr"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// AtomCatalog is the in-memory authz.Catalog (the real engine's Registry with atom rows).
type AtomCatalog = authz.MapRegistry

// AuditSink records the audit rows of denied security atoms; Err is returned by every call.
type AuditSink struct {
	mu   sync.Mutex
	Err  error
	rows []events.AuditRow
}

func (a *AuditSink) AuditDenied(_ context.Context, _ reqctx.Actor, row events.AuditRow) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rows = append(a.rows, row)
	return a.Err
}

// Rows returns a copy of the recorded rows.
func (a *AuditSink) Rows() []events.AuditRow {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]events.AuditRow(nil), a.rows...)
}

var (
	_ authz.Catalog       = AtomCatalog{}
	_ authz.Auditor       = (*AuditSink)(nil)
	_ authz.ErrorRenderer = authzerr.Renderer{}
)

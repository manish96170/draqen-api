// Package admission gates work per company: kill switches, token bucket, in-flight cap (F00 section 16.2).
//
// Owner feature: F00. Interfaces frozen by U42; implemented by a later F00 unit. Quotes multi-company-deployment.md section 8.1.
// A change to a signature needs a PR to the F00 owners.
package admission

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// Kind is the class of work being admitted.
type Kind string

const (
	KindAPIRead    Kind = "api_read"
	KindAPIWrite   Kind = "api_write"
	KindJob        Kind = "job"
	KindWebhookOut Kind = "webhook_out"
	KindEmailOut   Kind = "email_out"
	KindImport     Kind = "import"
	KindExport     Kind = "export"
	KindAI         Kind = "ai"
)

// Gate is the per-company admission control (multi-company-deployment.md section 8.1; F00 16.2, frozen by U42).
type Gate interface {
	// Enter applies kill switches, the company token bucket, the in-flight cap and the share cap.
	// The returned release func must be called (defer). Errors: tenancy.ErrTenantBusy (429/503 + Retry-After), tenancy.ErrTenantReadOnly.
	Enter(ctx context.Context, p tenancy.Placement, kind Kind) (release func(), err error)
}

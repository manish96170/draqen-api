// Package tenantkms provides per-company data keys and envelopes (F00 section 16.2).
//
// Owner feature: F00. Interfaces frozen by U42; implemented by a later F00 unit. Quotes multi-company-deployment.md sections 4.2 and 9.5.
// A change to a signature needs a PR to the F00 owners.
package tenantkms

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// ErrShredded is returned by Open and DataKey after Shred (multi-company-deployment.md section 9.5, crypto-shredding).
var ErrShredded = errors.New("tenantkms: company keys shredded")

// Key is a plaintext data key. It lives in the request or job context only, never in a package variable.
type Key struct {
	Gen   int
	Bytes []byte
}

// Sealed is an envelope: ciphertext bound to the context {workspace_id, purpose, v}.
type Sealed struct {
	WorkspaceID uuid.UUID
	Purpose     string
	Gen         int
	Data        []byte
}

// Provider gives per-company data keys (multi-company-deployment.md sections 4.2 and 9.5; F00 16.2, frozen by U42).
// No cloud types appear here (ADR-014): the shared_kek and company_cmk adapters live outside this package.
type Provider interface {
	// DataKey returns the plaintext data key for the generation (cached in memory <= 5 min, wiped on eviction).
	DataKey(ctx context.Context, p tenancy.Placement, gen int) (Key, error)
	Seal(ctx context.Context, p tenancy.Placement, purpose string, plaintext []byte) (Sealed, error)
	Open(ctx context.Context, p tenancy.Placement, purpose string, s Sealed) ([]byte, error)
	// Rotate re-wraps keys under a new generation without re-encrypting content.
	Rotate(ctx context.Context, p tenancy.Placement) (newGen int, err error)
	// Shred zeroes the wrapped keys and refuses later opens.
	Shred(ctx context.Context, p tenancy.Placement) error
}

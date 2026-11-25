package testkit

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

var _ entitlements.LicenseSource = (*LicenseFake)(nil)

// LicenseFake answers every licence lookup with one fixed state or error (a stand-in for the F25 verifier).
type LicenseFake struct {
	State entitlements.LicenseState
	Err   error
}

func (f *LicenseFake) License(context.Context, uuid.UUID, uuid.UUID) (entitlements.LicenseState, error) {
	return f.State, f.Err
}

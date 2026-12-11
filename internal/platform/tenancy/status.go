package tenancy

import "errors"

// Access is what a placement status does to a request (multi-company-deployment.md 4.5). Resolve hides provisioning and deleted
// placements (ErrUnknownTenant); every other status is returned and the caller applies AccessOf.
type Access struct {
	Reads      bool
	OwnerReads bool  // only the owner billing or export paths read
	Writes     bool  // false: WriteErr says why
	Jobs       bool  // jobs and relay run
	WriteErr   error // nil when Writes
}

// ErrPlacementFailed maps to 503 placement_failed.
var ErrPlacementFailed = errors.New("tenancy: placement failed")

// AccessOf returns the 4.5 table row of a status. An unknown status is treated as failed: fail closed.
func AccessOf(s Status) Access {
	switch s {
	case StatusActive, StatusExporting:
		return Access{Reads: true, Writes: true, Jobs: true}
	case StatusReadOnly:
		return Access{Reads: true, WriteErr: ErrTenantReadOnly}
	case StatusSuspended, StatusPendingDeletion:
		return Access{OwnerReads: true, WriteErr: ErrTenantReadOnly}
	case StatusMoving:
		return Access{Reads: true, Jobs: true, WriteErr: ErrTenantBusy}
	case StatusProvisioning, StatusDeleted:
		return Access{WriteErr: ErrUnknownTenant}
	}
	return Access{WriteErr: ErrPlacementFailed}
}

func hidden(s Status) bool { return s == StatusProvisioning || s == StatusDeleted }

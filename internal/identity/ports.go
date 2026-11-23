package identity

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Public interface of this module, declared by feature F02. No implementation yet.
// Principal, Workspace and Membership are the canonical types of F00 2.2 platform/tenancy; F02 extends them only by adding fields
// (construct with keyed fields), so nothing compiled against them changes.

// Principal is the authenticated caller before tenant resolution.
type Principal struct {
	UserID, ActiveWorkspaceID uuid.UUID
	Realm                     string // "workspace" | "instance"
	Credential                reqctx.Credential
}

type Workspace struct {
	ID     uuid.UUID
	Slug   string
	Status string // "active" | "suspended" | ...
}

type Membership struct {
	UserID, WorkspaceID uuid.UUID
	Status              string // must be "active" and unexpired
	MemberType          reqctx.MemberType
	ExpiresAt           *time.Time
	Epochs              reqctx.Epochs // from app.set_context
}

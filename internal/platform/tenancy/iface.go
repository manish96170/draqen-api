package tenancy

import (
	"context"

	"github.com/google/uuid"
)

// Principal, Workspace and Membership are placeholders for identity.Principal, identity.Workspace and identity.Membership
// (owned by feature 02). Feature 02 replaces them with type aliases; field sets here are the minimum F00 needs.
type Principal struct {
	UserID, ActiveWorkspaceID uuid.UUID
	Realm                     string // "workspace" | "instance"
}

type Workspace struct {
	ID     uuid.UUID
	Slug   string
	Status string // "active" | "suspended" | ...
}

type Membership struct {
	UserID, WorkspaceID uuid.UUID
	Status              string // must be "active" and unexpired
}

type Resolution struct {
	Workspace Workspace
	Member    Membership
}

// Middleware resolves the workspace from the X-Draqen-Workspace header (hdr) or the principal's active workspace.
type Middleware interface {
	Resolve(ctx context.Context, p Principal, hdr string) (Resolution, error)
}

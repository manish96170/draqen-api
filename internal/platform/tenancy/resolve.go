package tenancy

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// ErrWorkspaceNotFound and ErrNotMember are what the lookups return for an unknown workspace and a missing membership. Resolve answers
// both with ErrForbidden so a caller cannot probe which workspaces exist, and any other lookup error with ErrUnavailable (never its text).
// The router maps the four Resolve errors below to 400 validation_failed, 403 forbidden (reason workspace_mismatch or none) and 503; this
// package cannot import apperr (cycle through authz and db).
var (
	ErrWorkspaceNotFound = errors.New("tenancy: workspace not found")
	ErrNotMember         = errors.New("tenancy: not a member")
	ErrWorkspaceRequired = errors.New("tenancy: workspace required")
	ErrWorkspaceMismatch = errors.New("tenancy: token workspace and header differ")
	ErrForbidden         = errors.New("tenancy: forbidden")
	ErrUnavailable       = errors.New("tenancy: lookup unavailable")
)

// WorkspaceResolver is identity.WorkspaceResolver of F00 2.1 (slug or uuid, cached 60 s by the implementation). Declared here because
// internal/identity has no such port yet (no spec for its home beyond F00 2.1: owner question).
type WorkspaceResolver interface {
	Resolve(ctx context.Context, ref string) (identity.Workspace, error)
}

// MemberLookup loads the membership of a user in a workspace (a cached read-only lookup, F00 8.2). Unapproved: no spec names it; owner question.
type MemberLookup interface {
	Member(ctx context.Context, workspace, user uuid.UUID) (identity.Membership, error)
}

// Service is the resolution algorithm of F00 2.2 platform/tenancy.
type Service struct {
	ws      WorkspaceResolver
	members MemberLookup
	clock   clock.Clock
}

var _ Middleware = (*Service)(nil)

// NewService fails on a nil lookup (a boot error, never "allow"); a nil clock means the system clock.
func NewService(ws WorkspaceResolver, members MemberLookup, c clock.Clock) (*Service, error) {
	if ws == nil || members == nil {
		return nil, errors.New("tenancy: NewService needs a WorkspaceResolver and a MemberLookup")
	}
	if c == nil {
		c = clock.System()
	}
	return &Service{ws: ws, members: members, clock: c}, nil
}

func lookupErr(err, notFound error) error {
	if errors.Is(err, notFound) {
		return ErrForbidden
	}
	return ErrUnavailable
}

// Resolve picks the workspace (header slug or uuid, else the token's), compares it with the token's workspace for every credential except a
// session before the lookup when it can (a uuid), and requires an active, unexpired membership of the principal. The header is untrusted.
func (s *Service) Resolve(ctx context.Context, p identity.Principal, hdr string) (Resolution, error) {
	if p.Realm != "workspace" || p.UserID == uuid.Nil {
		return Resolution{}, ErrForbidden
	}
	bound := p.Credential.Kind != "session"
	ref := strings.TrimSpace(hdr)
	if ref == "" {
		if p.ActiveWorkspaceID == uuid.Nil {
			return Resolution{}, ErrWorkspaceRequired
		}
		ref = p.ActiveWorkspaceID.String()
	}
	if bound {
		if id, err := uuid.Parse(ref); p.ActiveWorkspaceID == uuid.Nil || (err == nil && id != p.ActiveWorkspaceID) {
			return Resolution{}, ErrWorkspaceMismatch
		}
	}
	w, err := s.ws.Resolve(ctx, ref)
	if err != nil {
		return Resolution{}, lookupErr(err, ErrWorkspaceNotFound)
	}
	switch {
	case w.ID == uuid.Nil:
		return Resolution{}, ErrForbidden
	case bound && w.ID != p.ActiveWorkspaceID:
		return Resolution{}, ErrWorkspaceMismatch
	}
	m, err := s.members.Member(ctx, w.ID, p.UserID)
	if err != nil {
		return Resolution{}, lookupErr(err, ErrNotMember)
	}
	live := m.ExpiresAt == nil || m.ExpiresAt.After(s.clock.Now())
	if m.UserID != p.UserID || m.WorkspaceID != w.ID || m.Status != "active" || !live {
		return Resolution{}, ErrForbidden
	}
	return Resolution{Workspace: w, Member: m}, nil
}

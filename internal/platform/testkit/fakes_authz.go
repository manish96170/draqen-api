package testkit

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

var errDenied = errors.New("testkit: denied")

// Snapshots returns empty snapshots at a fixed version.
type Snapshots struct{ Ver int64 }

func (s *Snapshots) Workspace(_ context.Context, _ db.Querier, ws uuid.UUID) (*authz.WorkspaceSnapshot, error) {
	return &authz.WorkspaceSnapshot{WorkspaceID: ws, AuthzVersion: s.Ver}, nil
}

func (s *Snapshots) Actor(_ context.Context, _ db.Querier, ws, u uuid.UUID) (*authz.ActorSnapshot, error) {
	return &authz.ActorSnapshot{WorkspaceID: ws, UserID: u, Status: "active"}, nil
}

func (s *Snapshots) Version(context.Context, db.Querier, uuid.UUID) (int64, error) { return s.Ver, nil }

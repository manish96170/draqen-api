package engine

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Pick and Effective expose the ACL core to the table tests.
var (
	Pick      = pick
	Effective = effective
)

// NoInheritance is the resolver for tests that need no ancestor inheritance. It is test-only: production passes SettingsInherit.
func NoInheritance(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}

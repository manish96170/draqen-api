//go:build dbtest

package engine_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/engine/acltest"
)

type nopMatcher struct{}

func (nopMatcher) Match(context.Context, json.RawMessage, any) (bool, error) { return true, nil }

type nopPolicy struct{}

func (nopPolicy) CanOverride(context.Context, db.Querier, reqctx.Actor, uuid.UUID) (bool, error) {
	return false, nil
}

func (nopPolicy) CanBypass(context.Context, db.Querier, reqctx.Actor, uuid.UUID) (uuid.UUID, bool, error) {
	return uuid.Nil, false, nil
}

func reqctxFor(r *dbRig, user string) context.Context {
	return reqctx.WithActor(context.Background(), r.actor(user))
}

func dTypeID() uuid.UUID  { return acltest.ID("type") }
func dIssueID() uuid.UUID { return acltest.ID("issue") }

func noInherit(t testing.TB) *engine.PgHoldings {
	t.Helper()
	h, err := engine.NewPgHoldings(engine.NoInheritance)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

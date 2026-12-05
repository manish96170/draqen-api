package platform

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type snaps struct{ authz.SnapshotLoader }

func (snaps) Epochs(context.Context, db.Querier, uuid.UUID, uuid.UUID) (reqctx.Epochs, error) {
	return reqctx.Epochs{}, nil
}

type flagSrc struct{}

func (flagSrc) Load(context.Context, uuid.UUID) ([]flags.Flag, error) { return nil, nil }

type store struct{ ratelimit.Store }

func TestWireFillsTheGeneratedCatalogues(t *testing.T) {
	o := Wire(bootstrap.Options{})
	if len(o.Routes) == 0 || o.AuthzCatalog == nil || o.Idempotency.RevealOnce == nil || o.Idempotency.ClaimOnly == nil {
		t.Fatalf("Wire left a catalogue empty: %d routes", len(o.Routes))
	}
	if !o.AuthzCatalog.Has("issue.read") {
		t.Error("the permission catalogue does not know issue.read")
	}
	kept := Wire(bootstrap.Options{Routes: o.Routes[:1]})
	if len(kept.Routes) != 1 {
		t.Error("Wire replaced a caller-supplied route table")
	}
}

func TestBuildAPIWithTheGeneratedRoutes(t *testing.T) {
	env := map[string]string{"DB_APP_DSN": "postgres://u:p@h/d", "QUEUE_MODE": "postgres"}
	o := Wire(bootstrap.Options{Lookup: func(k string) (string, bool) { v, ok := env[k]; return v, ok },
		Snapshots: snaps{}, FlagsSource: flagSrc{}, LimiterStore: store{}, Catalogue: func(string) (events.CatEvent, bool) { return events.CatEvent{}, false }})
	a, err := bootstrap.BuildWith(context.Background(), o, db.ProfileAPI, Modules()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	if a.Router == nil || a.DB == nil {
		t.Fatal("App not assembled")
	}
}

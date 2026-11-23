package idempotency

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

type recDB struct {
	db.DB
	got []db.TxOptions
}

var errStop = errors.New("stop")

func (d *recDB) WithTx(_ context.Context, o db.TxOptions, _ func(context.Context, db.Tx) error) error {
	d.got = append(d.got, o)
	if o.Placement == nil {
		return db.ErrNoPlacement
	}
	return errStop
}

type places struct{ p tenancy.Placement }

func (r places) Resolve(context.Context, uuid.UUID) (tenancy.Placement, error) { return r.p, nil }
func (places) BySlug(context.Context, string) (tenancy.Placement, error) {
	return tenancy.Placement{}, nil
}
func (places) Invalidate(uuid.UUID, int64) {}
func (places) List(context.Context, tenancy.ListFilter) ([]tenancy.Placement, error) {
	return nil, nil
}

func TestEveryStoreOperationCarriesThePlacementInMultiDB(t *testing.T) {
	ws := uuid.New()
	k := Key{Workspace: ws, Credential: CredentialRef{Kind: "apikey", ID: "a"}, Scope: Scope("POST", "/v1/x"), Value: "v"}
	c := Claim{Key: k, Gen: 5}
	ops := map[string]func(Store) error{
		"Begin":    func(s Store) error { _, err := s.Begin(context.Background(), k, []byte("h")); return err },
		"Extend":   func(s Store) error { return s.Extend(context.Background(), c) },
		"Complete": func(s Store) error { return s.Complete(context.Background(), c, Stored{Status: 200}) },
		"Withhold": func(s Store) error { return s.Withhold(context.Background(), c, 200) },
		"Release":  func(s Store) error { return s.Release(context.Background(), c) },
	}
	for name, op := range ops {
		bare := &recDB{}
		if err := op(NewPostgres(bare, clock.Fake(time.Unix(1, 0)), Options{})); !errors.Is(err, db.ErrNoPlacement) {
			t.Fatalf("%s without a resolver: %v", name, err)
		}
		d := &recDB{}
		s := NewPostgres(d, clock.Fake(time.Unix(1, 0)), Options{Placements: places{tenancy.Placement{WorkspaceID: ws, DatabaseRef: "db1"}}})
		if err := op(s); !errors.Is(err, errStop) || len(d.got) != 1 || d.got[0].Placement == nil || d.got[0].Placement.DatabaseRef != "db1" {
			t.Fatalf("%s must route through the workspace placement: %v %+v", name, err, d.got)
		}
	}
}

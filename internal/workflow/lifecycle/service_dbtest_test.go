//go:build dbtest

package lifecycle_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

func realService(t *testing.T) (*lifecycle.Service, *mem) {
	t.Helper()
	m := newMem()
	s, err := lifecycle.New(lifecycle.Deps{Authz: &testkit.Authorizer{}, Store: lifecycle.PgStore{}, Live: publish.PgStore{}, Drafts: publish.PgStore{},
		Registry: m, Emit: m, Entitlements: m})
	if err != nil {
		t.Fatal(err)
	}
	return s, m
}

func TestArchiveGuardAgainstTheDatabase(t *testing.T) {
	r := newRig(t)
	s, m := realService(t)
	for _, k := range []string{"bound", "def"} {
		err := r.tx(t, false, func(ctx context.Context, tx db.Tx) error { _, err := s.Archive(ctx, tx, r.actor(), did(k)); return err })
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != lifecycle.ProblemInUse {
			t.Errorf("%s: %v, want workflow_in_use", k, err)
		}
	}
	if len(m.events) != 0 {
		t.Fatalf("events %v", m.events)
	}
	var v lifecycle.View
	err := r.tx(t, false, func(ctx context.Context, tx db.Tx) (err error) {
		v, err = s.Archive(ctx, tx, r.actor(), did("free"))
		return err
	})
	if err != nil || v.ArchivedAt == nil || len(m.events) != 1 {
		t.Fatalf("free: %+v %v %v", v.ArchivedAt, err, m.events)
	}
	err = r.tx(t, false, func(ctx context.Context, tx db.Tx) (err error) {
		v, err = s.Restore(ctx, tx, r.actor(), did("free"))
		return err
	})
	if err != nil || v.ArchivedAt != nil || len(m.events) != 2 {
		t.Fatalf("restore: %v %v", err, m.events)
	}
}

func TestGetReadsUsageAndLiveDocument(t *testing.T) {
	r := newRig(t)
	s, _ := realService(t)
	var v lifecycle.View
	err := r.tx(t, true, func(ctx context.Context, tx db.Tx) (err error) {
		v, err = s.Get(ctx, tx, r.actor(), did("bound"), true)
		return err
	})
	if err != nil || v.Live == nil || v.Usage.Teams != 1 || v.Draft != nil {
		t.Fatalf("get %+v %v", v, err)
	}
	err = r.tx(t, true, func(ctx context.Context, tx db.Tx) error {
		_, err := s.Get(ctx, tx, r.actor(), did("nope"), false)
		return err
	})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Status != 404 {
		t.Fatalf("missing: %v", err)
	}
}

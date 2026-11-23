package entitlements_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

type apperrRenderer struct{}

func (apperrRenderer) Required(r *entitlements.RequiredError) error {
	e := apperr.EntitlementRequired(r.Feature)
	if r.HasLimit {
		e.Extensions["key"], e.Extensions["limit"], e.Extensions["used"] = r.Key, r.Limit, r.Used
	}
	return e
}

func TestRendererProducesEntitlementRequired(t *testing.T) {
	s := &src{}
	s.snap.PlanKey, s.snap.Features = "pro", features()
	e, err := entitlements.New(entitlements.Deps{Source: s, Epochs: &epochs{}, Clock: clock.Fake(t0), Errors: apperrRenderer{}})
	if err != nil {
		t.Fatal(err)
	}
	var ae *apperr.Error
	if err := e.Check(context.Background(), ws, "rules"); !errors.As(err, &ae) || ae.Code != apperr.CodeEntitlementRequired ||
		ae.Extensions["feature"] != "rules" || ae.Status != apperr.EntitlementStatusDefault {
		t.Fatalf("Check error = %#v", err)
	}
	if err := e.CheckLimit(context.Background(), ws, "members.max", 1, 1); !errors.As(err, &ae) || ae.Extensions["limit"] != int64(0) {
		t.Fatalf("CheckLimit error = %#v", err)
	}
}

//go:build dbtest

package config_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Init is idempotent, Bump creates a missing row, counts one step per call and never touches another workspace.
func TestInitAndBump(t *testing.T) {
	r := newRig(t, nil)
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		if err := config.Bump(ctx, tx, wsA, "roles"); err != nil {
			return err
		}
		if err := config.Init(ctx, tx, wsA); err != nil {
			return err
		}
		for _, k := range []string{"fields", "fields", "workflow", "terminology", "settings", "branding", "regional", "rules"} {
			if err := config.Bump(ctx, tx, wsA, k); err != nil {
				return err
			}
		}
		return nil
	})
	want := "2 3 2 2 2 2 2 2" // roles (created by the first bump), fields twice, the rest once
	got := r.scalar(t, wsA, `SELECT roles_epoch || ' ' || fields_epoch || ' ' || workflow_epoch || ' ' || terminology_epoch || ' ' || settings_epoch || ' ' || branding_epoch || ' ' || regional_epoch || ' ' || rules_epoch FROM config_epochs`)
	if got != want {
		t.Errorf("epochs %q, want %q", got, want)
	}
	if got := r.scalar(t, wsB, `SELECT count(*)::text FROM config_epochs`); got != "0" {
		t.Errorf("another workspace sees %s epoch rows", got)
	}
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		if err := config.Bump(ctx, tx, wsB, "roles"); !errors.Is(err, config.ErrNoTxContext) {
			t.Errorf("bump of a workspace the transaction is not for: %v", err)
		}
		if err := config.Bump(ctx, tx, wsA, "colour"); !errors.Is(err, config.ErrUnknownEpoch) {
			t.Errorf("unknown kind: %v", err)
		}
		return nil
	})
}

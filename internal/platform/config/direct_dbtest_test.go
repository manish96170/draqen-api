//go:build dbtest

package config_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Free and Pro have no draft_publish: staging is refused, DirectPublish creates and publishes in one transaction.
func TestDirectPublishWithoutDraftPublish(t *testing.T) {
	r := newRig(t, denyEnt{})
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		_, err := r.eng.Open(ctx, tx, subj, admin)
		return err
	})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeEntitlementRequired {
		t.Fatalf("Open without the plan feature: %v", err)
	}
	for n := 1; n <= 2; n++ {
		r.must(t, func(ctx context.Context, tx db.Tx) error {
			v, err := r.eng.DirectPublish(ctx, tx, subj, json.RawMessage(`{"n":`+string(rune('0'+n))+`}`), admin)
			if err != nil || v.Number != n {
				t.Errorf("direct publish %d: %+v %v", n, v, err)
			}
			return err
		})
	}
	if got := r.scalar(t, wsA, `SELECT count(*)::text FROM config_drafts WHERE status = 'published' AND published_version_id IS NOT NULL`); got != "2" {
		t.Errorf("published drafts %s, want 2", got)
	}
	if got := r.scalar(t, wsA, `SELECT workflow_epoch::text FROM config_epochs`); got != "3" {
		t.Errorf("workflow_epoch %s, want 3 (one bump per publish)", got)
	}
}

// Everything of a publish is one transaction: a failing Apply leaves no version, no epoch bump, no event, no draft change, and what Apply wrote is gone.
func TestFailedApplyRollsBackEverything(t *testing.T) {
	r := newRig(t, nil)
	var d config.Draft
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		d, err = r.eng.Open(ctx, tx, subj, admin)
		if err == nil {
			d, err = r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{"a":1}`), d.Version, admin)
		}
		return err
	})
	r.dom.touch = `UPDATE config_epochs SET branding_epoch = branding_epoch + 5`
	r.dom.applyErr = errors.New("apply failed")
	r.dom.epochs = []string{"fields"}
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		_, err := r.eng.Publish(ctx, tx, d.ID, "", admin)
		return err
	})
	if !errors.Is(err, r.dom.applyErr) {
		t.Fatalf("publish: %v", err)
	}
	for sql, want := range map[string]string{
		`SELECT count(*)::text FROM config_versions`:                       "0",
		`SELECT status FROM config_drafts`:                                 "open",
		`SELECT version::text FROM config_drafts`:                          "2",
		`SELECT coalesce(max(branding_epoch), 1)::text FROM config_epochs`: "1",
		`SELECT coalesce(max(workflow_epoch), 1)::text FROM config_epochs`: "1",
	} {
		if got := r.scalar(t, wsA, sql); got != want {
			t.Errorf("%s = %s, want %s", sql, got, want)
		}
	}
	if n := len(r.outboxOf(t, wsA, "config_version.published")); n != 0 {
		t.Errorf("%d events survived the rollback", n)
	}
}

// An epoch the domain reports but did not declare cannot be bumped after its rows were written (lock order), so the publish fails whole.
func TestUndeclaredEpochFailsThePublish(t *testing.T) {
	r := newRig(t, nil)
	r.dom.epochs = []string{"terminology"}
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		_, err := r.eng.DirectPublish(ctx, tx, subj, json.RawMessage(`{"a":1}`), admin)
		return err
	})
	if !errors.Is(err, config.ErrUndeclaredEpoch) {
		t.Fatalf("got %v", err)
	}
}

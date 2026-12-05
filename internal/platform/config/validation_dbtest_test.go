//go:build dbtest

package config_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// An invalid draft is refused with 422 validation_failed and goes back to open with the result stored; nothing is applied.
func TestPublishRefusesAnInvalidDraft(t *testing.T) {
	r := newRig(t, nil)
	r.dom.invalid = func(doc json.RawMessage) bool { return strings.Contains(string(doc), "bad") }
	var d config.Draft
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		if d, err = r.eng.Open(ctx, tx, subj, admin); err == nil {
			d, err = r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{"a":"bad"}`), d.Version, admin)
		}
		return err
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := r.eng.Publish(ctx, tx, d.ID, "", admin)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed || len(ae.Fields) != 1 || ae.Fields[0].Code != "workflow.no_default_status" {
			t.Errorf("publish: %v", err)
		}
		return nil // committed on purpose: the status must already be open
	})
	if got := r.scalar(t, wsA, `SELECT status || ' ' || (validation->>'ok') FROM config_drafts WHERE id = $1`, d.ID); got != "open false" {
		t.Errorf("draft %q", got)
	}
	if r.dom.applied != 0 {
		t.Error("Apply ran for an invalid draft")
	}
}

// Above 200 KB the request does not validate: with the job kind enabled it is enqueued, otherwise the request validates inline.
func TestLargeDraftValidationGoesToTheJob(t *testing.T) {
	r := newRig(t, nil)
	big := json.RawMessage(`{"pad":"` + strings.Repeat("x", config.SyncValidateLimit+10) + `"}`)
	var d config.Draft
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		if d, err = r.eng.Open(ctx, tx, subj, admin); err == nil {
			d, err = r.eng.Save(ctx, tx, d.ID, big, d.Version, admin)
		}
		return err
	})
	r.d.OwnerExec(t, `UPDATE job_kinds SET enabled = false WHERE key = 'config.validate_draft'`)
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		v, err := r.eng.Validate(ctx, tx, d.ID)
		if err != nil || v.Pending || !v.OK {
			t.Errorf("disabled kind must validate inline: %+v %v", v, err)
		}
		return err
	})
	r.d.OwnerExec(t, `UPDATE job_kinds SET enabled = true WHERE key = 'config.validate_draft'`)
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		v, err := r.eng.Validate(ctx, tx, d.ID)
		if err != nil || !v.Pending {
			t.Errorf("enabled kind must enqueue: %+v %v", v, err)
		}
		return err
	})
	if got := r.scalar(t, wsA, `SELECT count(*)::text FROM jobs WHERE kind = 'config.validate_draft'`); got != "1" {
		t.Errorf("jobs %s, want 1", got)
	}
}

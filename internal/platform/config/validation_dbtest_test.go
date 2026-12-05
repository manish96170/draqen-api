//go:build dbtest

package config_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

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
		out, err := r.eng.Publish(ctx, tx, d.ID, "", admin)
		if err != nil || out.Outcome != config.OutcomeInvalid || len(out.Validation.Errors) != 1 || out.Validation.Errors[0].Code != "workflow.no_default_status" {
			t.Errorf("publish: %+v %v", out, err)
		}
		return err // committed: the status and the result persist
	})
	if got := r.scalar(t, wsA, `SELECT status || ' ' || (validation->>'ok') FROM config_drafts WHERE id = $1`, d.ID); got != "open false" {
		t.Errorf("draft %q", got)
	}
	if r.dom.applied != 0 {
		t.Error("Apply ran for an invalid draft")
	}
}

// With AsyncValidation, above 200 KB the request does not validate: with the job kind enabled it is enqueued, otherwise the request validates inline.
// Without it (the default) every size is validated inline and nothing stays Pending.
func TestLargeDraftValidationGoesToTheJob(t *testing.T) {
	r := newRigWith(t, nil, true)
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

func TestLargeDraftIsValidatedInlineByDefault(t *testing.T) {
	r := newRig(t, nil)
	big := json.RawMessage(`{"pad":"` + strings.Repeat("x", config.SyncValidateLimit+10) + `"}`)
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		d, err := r.eng.Open(ctx, tx, subj, admin)
		if err == nil {
			d, err = r.eng.Save(ctx, tx, d.ID, big, d.Version, admin)
		}
		if err != nil {
			return err
		}
		v, err := r.eng.Validate(ctx, tx, d.ID)
		if err != nil || v.Pending || !v.OK {
			t.Errorf("default must validate inline: %+v %v", v, err)
		}
		return err
	})
	if got := r.scalar(t, wsA, `SELECT count(*)::text FROM jobs WHERE kind = 'config.validate_draft'`); got != "0" {
		t.Errorf("a job was enqueued: %s", got)
	}
}

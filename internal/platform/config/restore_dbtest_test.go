//go:build dbtest

package config_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (r *rig) publish(t *testing.T, doc string) config.Version {
	t.Helper()
	var v config.Version
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		v, err = r.eng.DirectPublish(ctx, tx, subj, json.RawMessage(doc), admin)
		return err
	})
	return v
}

// Restore opens a draft of the old snapshot; publishing it writes the next version with source restore and the restored event.
func TestRestoreThenPublish(t *testing.T) {
	r := newRig(t, nil)
	r.publish(t, `{"v":"one"}`)
	r.publish(t, `{"v":"two"}`)
	var d config.Draft
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		d, err = r.eng.Restore(ctx, tx, subj, 1, admin)
		if _, again := r.eng.Restore(ctx, tx, subj, 1, admin); !errors.Is(again, config.ErrDraftExists) {
			t.Errorf("a second restore while a draft is open: %v", again)
		}
		return err
	})
	if d.BaseVersion != 2 || !jsonEq(d.Document, `{"v":"one"}`) {
		t.Fatalf("restore draft %+v", d)
	}
	var v config.Version
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		v, err = r.eng.Publish(ctx, tx, d.ID, "undo", admin)
		return err
	})
	if v.Number != 3 {
		t.Fatalf("version %+v", v)
	}
	if got := r.scalar(t, wsA, `SELECT source || ' ' || restored_from_version FROM config_versions WHERE id = $1`, v.ID); got != "restore 1" {
		t.Errorf("version row %q", got)
	}
	if n := len(r.outboxOf(t, wsA, "config_version.restored")); n != 1 {
		t.Errorf("restored events %d", n)
	}
	if n := len(r.outboxOf(t, wsA, "config_version.published")); n != 2 {
		t.Errorf("published events %d, want the two direct publishes only", n)
	}
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := r.eng.Restore(ctx, tx, subj, 99, admin)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != apperr.CodeNotFound {
			t.Errorf("restore of a missing version: %v", err)
		}
		return nil
	})
}

func TestDraftLifecycleGuards(t *testing.T) {
	r := newRig(t, nil)
	var d config.Draft
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		d, err = r.eng.Open(ctx, tx, subj, admin)
		return err
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{"a":1}`), d.Version+4, admin)
		if !errors.Is(err, config.ErrStaleVersion) {
			t.Errorf("save on a stale editor version: %v", err)
		}
		_, err = r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{"a":1,"a":2}`), d.Version, admin)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed {
			t.Errorf("save of a document without a canonical form: %v", err)
		}
		return nil
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error { return r.eng.Discard(ctx, tx, d.ID, admin) })
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, e1 := r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{}`), d.Version, admin)
		_, e2 := r.eng.Publish(ctx, tx, d.ID, "", admin)
		if !errors.Is(e1, config.ErrDraftNotOpen) || !errors.Is(e2, config.ErrDraftNotOpen) {
			t.Errorf("a discarded draft: save %v, publish %v", e1, e2)
		}
		return nil
	})
	if n := len(r.outboxOf(t, wsA, "config_draft.discarded")); n != 1 {
		t.Errorf("discarded events %d", n)
	}
	// the subject is free again, and another workspace never sees the draft
	r.must(t, func(ctx context.Context, tx db.Tx) error { _, err := r.eng.Open(ctx, tx, subj, admin); return err })
	err := r.tx(wsB, func(ctx context.Context, tx db.Tx) error { return r.eng.Discard(ctx, tx, d.ID, admin) })
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeNotFound {
		t.Errorf("discard from another workspace: %v", err)
	}
}

func jsonEq(got json.RawMessage, want string) bool {
	var a, b any
	return json.Unmarshal(got, &a) == nil && json.Unmarshal([]byte(want), &b) == nil && reflect.DeepEqual(a, b)
}

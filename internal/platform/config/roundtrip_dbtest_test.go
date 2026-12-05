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

// The checksum is a function of the value: what is hashed before the document is stored equals what is hashed after jsonb returned it.
func TestChecksumSurvivesTheJsonbRoundTrip(t *testing.T) {
	r := newRig(t, nil)
	docs := []string{
		`{"n":1e30}`, `{"n":1.0}`, `{"n":-0}`, `{"n":0.0}`, `{"n":1E+2}`, `{"n":12345678901234567890123456789}`, `{"n":9007199254740993}`,
		`{"n":3.0000000000000000001}`, `{"n":0.1,"m":[1.50,-2.5e-7]}`, `{"n":1e-300}`, `{"n":123456789.123456789e5}`, `{"s":"é😀\u00e9","k":null}`,
		`{"b":{"z":1,"a":[true,false,null,"x"]},"a":1}`,
	}
	for _, doc := range docs {
		var v config.Version
		r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
			v, err = r.eng.DirectPublish(ctx, tx, subj, json.RawMessage(doc), admin)
			return err
		})
		var snap json.RawMessage
		var stored string
		err := r.dbh.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
			return q.QueryRow(ctx, `SELECT snapshot, checksum FROM config_versions WHERE id = $1`, v.ID).Scan(&snap, &stored)
		})
		before, e1 := config.Checksum(json.RawMessage(doc))
		after, e2 := config.Checksum(snap)
		if err != nil || e1 != nil || e2 != nil || before != after || stored != before {
			t.Errorf("%s: stored %s, before %s, after %s (%s) %v %v %v", doc, stored, before, after, snap, err, e1, e2)
		}
	}
}

// What jsonb or the hash cannot hold is refused before anything is written.
func TestDocumentsJsonbRefusesAreValidationErrors(t *testing.T) {
	r := newRig(t, nil)
	for _, doc := range []string{`{"a":1,"a":2}`, `{"s":"\u0000"}`, `{"s":"\ud800"}`, `{"n":1e999}`, "{\"s\":\"\xff\"}"} {
		err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
			_, err := r.eng.DirectPublish(ctx, tx, subj, json.RawMessage(doc), admin)
			return err
		})
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed {
			t.Errorf("%q: %v", doc, err)
		}
	}
	if got := r.scalar(t, wsA, `SELECT count(*)::text FROM config_drafts`); got != "0" {
		t.Errorf("%s drafts left behind", got)
	}
}

// A DirectPublish the domain rejects leaves no draft, no version and no epoch change.
func TestDirectPublishOfAnInvalidDocumentLeavesNothing(t *testing.T) {
	r := newRig(t, nil)
	r.dom.invalid = func(json.RawMessage) bool { return true }
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		_, err := r.eng.DirectPublish(ctx, tx, subj, json.RawMessage(`{"a":1}`), admin)
		return err
	})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed {
		t.Fatalf("got %v", err)
	}
	if got := r.scalar(t, wsA, `SELECT (SELECT count(*) FROM config_drafts) || ' ' || (SELECT count(*) FROM config_versions)`); got != "0 0" {
		t.Errorf("drafts and versions: %s", got)
	}
}

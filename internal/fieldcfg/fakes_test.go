package fieldcfg_test

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

type fakeLoader struct {
	rows []fieldcfg.Row
	defs []fieldcfg.CustomDef
}

func (f fakeLoader) Rows(context.Context, db.Querier, uuid.UUID, uuid.UUID, *uuid.UUID) ([]fieldcfg.Row, error) {
	return f.rows, nil
}

func (f fakeLoader) Defs(context.Context, db.Querier, uuid.UUID) ([]fieldcfg.CustomDef, error) {
	return f.defs, nil
}

// mapReader reads a map[string]json.RawMessage state; a missing key is not present.
type mapReader struct{}

func (mapReader) Value(state any, field string) (json.RawMessage, bool, error) {
	raw, ok := state.(map[string]json.RawMessage)[field]
	return raw, ok, nil
}

type fakeStatus map[uuid.UUID]string

func (f fakeStatus) Category(_ context.Context, _ db.Querier, _, s uuid.UUID) (string, error) {
	return f[s], nil
}

type fakeSeeds struct{}

func (fakeSeeds) Value(_ context.Context, _ db.Querier, _ fieldcfg.DefaultsInput, field, kind string) (json.RawMessage, bool, error) {
	return json.RawMessage(`"` + kind + `"`), field == "custom:owner", nil
}

func state(kv ...string) map[string]json.RawMessage {
	m := map[string]json.RawMessage{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = json.RawMessage(kv[i+1])
	}
	return m
}

func svc(rows []fieldcfg.Row, defs ...fieldcfg.CustomDef) *fieldcfg.Service {
	return &fieldcfg.Service{Loader: fakeLoader{rows, defs}, Reader: mapReader{}, Seeds: fakeSeeds{}, Status: fakeStatus{done: "completed"}}
}

var done = uuid.MustParse("00000000-0000-4000-8000-0000000000c1")

func errorsAs(err error, target any) bool { return errors.As(err, target) }

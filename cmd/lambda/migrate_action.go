package main

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// migrateInvoke routes a payload: one with an "action" key is a direct invoke of the pipeline (`up|status|check-contract|bootstrap|roles`, strict
// parsing, no other field allowed, so a payload that also carries a RequestType or a tick is refused); every other payload keeps the custom-resource
// and tick path unchanged.
func migrateInvoke(cr, action boot.Invoke) boot.Invoke {
	return func(ctx context.Context, payload []byte) ([]byte, error) {
		// Equal or case-variant keys would let the decoder and a reader disagree about the event (RequestType Delete versus Create).
		// A Delete never reads its properties, so only its top level is checked: a stack delete must not be blocked by a property it ignores.
		depth := -1
		var rt struct {
			RequestType string `json:"RequestType"`
		}
		if json.Unmarshal(payload, &rt) == nil && rt.RequestType == "Delete" {
			depth = 1
		}
		if err := migrate.RejectDuplicateKeysToDepth(payload, depth); err != nil {
			return nil, &boot.SafeError{Class: "bad-event", Msg: "the event is not valid JSON for this function", Cause: err}
		}
		var probe map[string]json.RawMessage
		if json.Unmarshal(payload, &probe) == nil {
			if _, ok := probe["action"]; ok {
				return action(ctx, payload)
			}
		}
		return cr(ctx, payload)
	}
}

// actionInvoke serves the action events. A failure is a SafeError that carries the fixed code and text of migrate.ActionError, never a cause.
func actionInvoke(in boot.Inputs, backend migrate.Backend) boot.Invoke {
	var once sync.Once
	var built migrate.Backend
	var buildErr error
	return func(ctx context.Context, payload []byte) ([]byte, error) {
		ev, err := migrate.ParseActionEvent(payload)
		if err != nil {
			return nil, safeAction(err)
		}
		b := backend
		if b == nil {
			once.Do(func() { built, buildErr = productionBackend(in) })
			if buildErr != nil {
				return nil, safeAction(buildErr)
			}
			b = built
		}
		res, err := migrate.Handler{B: b}.Handle(ctx, ev)
		if err != nil {
			return nil, safeAction(err)
		}
		return json.Marshal(res)
	}
}

func safeAction(err error) error {
	var ae *migrate.ActionError
	if errors.As(err, &ae) {
		return &boot.SafeError{Class: ae.Code, Msg: ae.Msg, Cause: err}
	}
	var re *migrate.RolesError
	if errors.As(err, &re) {
		return &boot.SafeError{Class: "config", Msg: "the bootstrap settings are not valid", Cause: err}
	}
	return &boot.SafeError{Class: "migrate_failed", Msg: "migrate: failed (details withheld)", Cause: err}
}

// productionBackend builds the dependencies from the environment; the secrets are read through the SSM client of the process when an action needs them.
func productionBackend(in boot.Inputs) (migrate.Backend, error) {
	secrets := bootstrap.NewSecrets(in.SSM)
	get := func(k string) string { v, _ := in.Lookup(k); return v }
	d, err := migrate.LambdaDepsFromEnv(get, func(ctx context.Context, name string) (string, error) {
		got, err := secrets.Get(ctx, name)
		if err != nil || got[name] == "" {
			return "", errors.New("secret could not be read")
		}
		return got[name], nil
	})
	if err != nil {
		return nil, err
	}
	d.Clock = in.Clock
	d.Verify = func(ctx context.Context, c *pgx.Conn) error { return db.AssertRoles(ctx, c) }
	return migrate.NewLambdaBackend(d), nil
}

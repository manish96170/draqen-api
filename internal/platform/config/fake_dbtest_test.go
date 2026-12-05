//go:build dbtest

package config_test

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// fakeDomain keeps its live state in memory: Apply makes the draft live. Fields steer the failure cases.
type fakeDomain struct {
	mu        sync.Mutex
	entered   chan struct{} // closed-by-send when Apply starts, when set
	hold      chan struct{} // Apply waits for it to be closed, when set
	name, ent string
	live      json.RawMessage
	invalid   func(doc json.RawMessage) bool
	applyErr  error
	touch     string // a statement Apply runs in the publish transaction (to prove the rollback)
	epochs    []string
	applied   int
}

func (f *fakeDomain) Name() string           { return f.name }
func (f *fakeDomain) EntitlementKey() string { return f.ent }

func (f *fakeDomain) Snapshot(context.Context, db.Querier, uuid.UUID, config.Subject) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.live, nil
}

func (f *fakeDomain) Validate(_ context.Context, _ db.Querier, _ uuid.UUID, _ config.Subject, doc json.RawMessage) (config.Validation, error) {
	v := config.Validation{OK: true, Warnings: []config.Issue{{Code: "w.one", Path: "/a"}}}
	if f.invalid != nil && f.invalid(doc) {
		v = config.Validation{Errors: []config.Issue{{Code: "workflow.no_default_status", Path: "/statuses", Message: "no default status"}}}
	}
	return v, nil
}

func (f *fakeDomain) Apply(ctx context.Context, tx db.Tx, _ *events.Unit, _ uuid.UUID, _ config.Subject, _, draft json.RawMessage) (config.Applied, error) {
	if f.touch != "" {
		if _, err := tx.Exec(ctx, f.touch); err != nil {
			return config.Applied{}, err
		}
	}
	if f.applyErr != nil {
		return config.Applied{}, f.applyErr
	}
	if f.entered != nil {
		f.entered <- struct{}{}
		<-f.hold
	}
	f.mu.Lock()
	f.live = draft
	f.applied++
	f.mu.Unlock()
	return config.Applied{Epochs: f.epochs}, nil
}

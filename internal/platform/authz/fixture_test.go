package authz_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

func id(n int) uuid.UUID { return uuid.MustParse("00000000-0000-0000-0000-" + pad(n)) }

func pad(n int) string {
	s := "000000000000"
	d := []byte(s)
	for i := len(d) - 1; n > 0 && i >= 0; i-- {
		d[i] = byte('0' + n%10)
		n /= 10
	}
	return string(d)
}

var (
	wsID = id(1)
	t0   = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
)

type fakeQ struct{ db.Querier }

// world is the fake SnapshotLoader, Entitlements and Settings in one place; it counts loads.
type world struct {
	mu               sync.Mutex
	ws               *authz.WorkspaceSnapshot
	actors           map[uuid.UUID]*authz.ActorSnapshot
	epochs           map[uuid.UUID]reqctx.Epochs
	wsLoads, acLoads int
	entOff           map[string]bool
	settingOff       bool
	block            chan struct{}
}

func (w *world) Workspace(_ context.Context, _ db.Querier, ws uuid.UUID) (*authz.WorkspaceSnapshot, error) {
	w.mu.Lock()
	w.wsLoads++
	s, b := w.ws, w.block
	w.mu.Unlock()
	if b != nil {
		<-b
	}
	return s, nil
}

func (w *world) Actor(_ context.Context, _ db.Querier, _, u uuid.UUID) (*authz.ActorSnapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.acLoads++
	return w.actors[u], nil
}

func (w *world) Epochs(_ context.Context, _ db.Querier, _, u uuid.UUID) (reqctx.Epochs, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.epochs[u], nil
}

type fakeEnt struct {
	entitlements.Service
	w *world
}

func (f fakeEnt) Has(_ context.Context, _ uuid.UUID, k string) bool { return !f.w.entOff[k] }

type fakeSet struct {
	settings.Service
	w *world
}

func (f fakeSet) Resolve(context.Context, db.Querier, uuid.UUID, settings.Key, settings.Context) (settings.Resolved, error) {
	return settings.Resolved{Value: json.RawMessage(map[bool]string{true: "false", false: "true"}[f.w.settingOff])}, nil
}

type fakeAudit struct {
	mu   sync.Mutex
	rows []map[string]any
	err  error
}

func (f *fakeAudit) AuditDenied(_ context.Context, _ reqctx.Actor, row events.AuditRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows = append(f.rows, row.Details)
	if row.Action != "authz.denied" || row.Outcome != "denied" || row.Level != "security" {
		return errors.New("bad audit row")
	}
	return f.err
}

func newEngine(t *testing.T, w *world, clk clock.Clock, mod func(*authz.Deps)) authz.Authorizer {
	t.Helper()
	d := authz.Deps{Snapshots: w, Entitlements: fakeEnt{w: w}, Settings: fakeSet{w: w}, Clock: clk, Registry: registry(), Auditor: &fakeAudit{}}
	if mod != nil {
		mod(&d)
	}
	return authz.New(d)
}

func txCtx(user uuid.UUID, ep reqctx.Epochs) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: wsID, User: user, Epochs: ep, Q: fakeQ{}, Simulated: true})
}

var epA = reqctx.Epochs{Roles: 5, Subject: 7}

//go:build dbtest

package customers_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// memFX is the FXSettings port over memory: the registry rows of customers.fx_rates and customers.currency are not in the settings registry yet.
type memFX struct {
	mu sync.Mutex
	st customers.FXStored
}

func (m *memFX) LoadFX(_ context.Context, _ db.Querier, _ uuid.UUID, _ bool) (customers.FXStored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.st.Found && m.st.Table.Base == "" {
		return customers.FXStored{Table: customers.Table{Base: "USD", Rates: map[string]customers.Rate{}}}, nil
	}
	return m.st, nil
}

func (m *memFX) SaveFX(_ context.Context, _ db.Tx, _ uuid.UUID, t customers.Table) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st = customers.FXStored{Found: true, Table: t, Version: m.st.Version + 1}
	return m.st.Version, nil
}

type memNotifier struct {
	mu   sync.Mutex
	keys []string
	cur  [][]string
	at   map[string]time.Time
}

func (n *memNotifier) MissingRates(_ context.Context, _ db.Tx, _ uuid.UUID, ccys []string, key string, w time.Duration) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.at == nil {
		n.at = map[string]time.Time{}
	}
	if at, ok := n.at[key]; ok && time.Since(at) < w {
		return nil
	}
	n.at[key] = time.Now()
	n.keys, n.cur = append(n.keys, key), append(n.cur, ccys)
	return nil
}

func fxRig(t *testing.T, tag string) (*rig, *memFX) {
	t.Helper()
	m := &memFX{}
	r := newRigOpts(t, tag, u05, func(o *customers.Options) { o.FX = m })
	return r, m
}

func nums(kv ...string) map[string]json.Number {
	out := map[string]json.Number{}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i]] = json.Number(kv[i+1])
	}
	return out
}

func (r *rig) rebaseJob(t *testing.T, m *memFX, n *memNotifier, batch int) *customers.RebaseJob {
	t.Helper()
	j, err := customers.NewRebaseJob(customers.RebaseJob{DB: r.h, Store: customers.PgStore{}, FX: m, Notifier: n, Batch: batch})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func (r *rig) arrBase(t *testing.T, name string) (cents *int64, ver *string) {
	t.Helper()
	cn := r.ownerConn(t)
	if err := cn.QueryRow(bg, `SELECT arr_base_cents, arr_base_fx_version FROM customers WHERE workspace_id = $1 AND name = $2`, r.ws, name).Scan(&cents, &ver); err != nil {
		t.Fatal(err)
	}
	return cents, ver
}

func (r *rig) addARR(t *testing.T, name, cur string, cents int64) {
	t.Helper()
	r.create(t, "admin", customers.CreateInput{Name: name, ARRCents: &cents, Currency: &cur})
}

func mustRaw(v any) []byte {
	raw, _ := json.Marshal(v)
	return raw
}

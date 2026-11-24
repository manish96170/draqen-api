package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

// LagAlertType is the instance event raised when the oldest unrelayed row is older than RelayConfig.LagAlert (events.md, `tick-health`).
const LagAlertType = "system.outbox_lag_alert"

// Lag is the state of the outbox: the unrelayed rows and the age of the oldest one.
type Lag struct {
	Unrelayed int
	Oldest    time.Duration
}

const (
	lagSQL   = `SELECT count(*), coalesce(extract(epoch FROM now() - min(created_at)), 0)::float8 FROM outbox WHERE relayed_at IS NULL`
	stateSQL = `INSERT INTO outbox_relay_state (relay_name, topics, last_relayed_at, lag_seconds) VALUES ($1, '{}', CASE WHEN $2::int > 0 THEN now() END, $3::int)
 ON CONFLICT (relay_name) DO UPDATE SET lag_seconds = $3::int,
 last_relayed_at = CASE WHEN $2::int > 0 THEN now() ELSE outbox_relay_state.last_relayed_at END`
	alertLock   = `SELECT pg_try_advisory_xact_lock(hashtextextended('outbox-lag-alert', 0))`
	alertRecent = `SELECT EXISTS (SELECT 1 FROM outbox WHERE workspace_id IS NULL AND type = $2 AND created_at > now() - make_interval(secs => $1::float8))`
	oldestSQL   = `SELECT id FROM outbox WHERE relayed_at IS NULL ORDER BY created_at LIMIT 1`
	alertInsert = `INSERT INTO outbox (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
 VALUES ($1, now(), NULL, NULL, 0, $2, 'system', $1, $3, $4, $5::jsonb, $6)`
)

// Health measures the lag, reports outbox_lag_seconds and outbox_unrelayed, records lag_seconds in outbox_relay_state (relayed is how many rows
// the caller just relayed) and raises the alert event once per alert window. A read error is returned, never read as "no lag". Used by the
// loop and by the `tick-health` scheduler tick.
func (r *PGRelay) Health(ctx context.Context, relayed int) (lag Lag, err error) {
	err = r.cfg.DB.WithTx(ctx, db.TxOptions{System: true, Placement: r.cfg.Placement}, func(ctx context.Context, tx db.Tx) error {
		var secs float64
		if e := sqlRow(ctx, tx, lagSQL).Scan(&lag.Unrelayed, &secs); e != nil {
			return e
		}
		lag.Oldest = time.Duration(secs * float64(time.Second))
		_, e := sqlExec(ctx, tx, stateSQL, r.cfg.Name, relayed, int32(min(secs, math.MaxInt32)))
		return e
	})
	if err != nil {
		return Lag{}, failure("health", err)
	}
	r.count(ctx, "outbox_lag_seconds", lag.Oldest.Seconds())
	r.count(ctx, "outbox_unrelayed", float64(lag.Unrelayed))
	if lag.Oldest <= r.cfg.LagAlert {
		return lag, nil
	}
	// The alert row is written in a transaction of its own: a missing catalogue or a refused insert must not roll back or hide the measured lag.
	if aerr := r.cfg.DB.WithTx(ctx, db.TxOptions{System: true, Placement: r.cfg.Placement}, func(ctx context.Context, tx db.Tx) error {
		return r.alert(ctx, tx, lag)
	}); aerr != nil {
		r.count(ctx, "outbox_lag_alert_errors_total", 1)
		return lag, failure("lag alert", aerr)
	}
	return lag, nil
}

func (r *PGRelay) healthTick(ctx context.Context, relayed int) {
	now := r.cfg.Clock.Now()
	r.mu.Lock()
	due := relayed > 0 || now.Sub(r.health) >= r.cfg.Idle
	if due {
		r.health = now
	}
	r.mu.Unlock()
	if due {
		if _, err := r.Health(ctx, relayed); err != nil {
			r.count(ctx, "relay_health_errors_total", 1)
		}
	}
}

// alert writes the instance event in the caller's system transaction (rows with workspace_id NULL, RelayContract), at most once per LagAlert.
func (r *PGRelay) alert(ctx context.Context, tx db.Tx, lag Lag) error {
	var got, recent bool
	if e := sqlRow(ctx, tx, alertLock).Scan(&got); e != nil || !got {
		return e
	}
	if e := sqlRow(ctx, tx, alertRecent, r.cfg.LagAlert.Seconds(), LagAlertType).Scan(&recent); e != nil || recent {
		return e
	}
	cat := depsFrom(ctx).Catalogue
	if cat == nil {
		return ErrNoCatalogue
	}
	ev, ok := cat(LagAlertType)
	if !ok {
		return ErrUnknownType
	}
	var oldest uuid.UUID
	if e := sqlRow(ctx, tx, oldestSQL).Scan(&oldest); e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	id := ids.New()
	body, _ := json.Marshal(map[string]any{"v": 1, "lag_s": int(lag.Oldest.Seconds()), "unrelayed": lag.Unrelayed, "oldest_id": oldest})
	env, err := json.Marshal(wire{SchemaVersion: 1, ID: id, Type: LagAlertType, WorkspaceID: uuid.Nil,
		Entity: map[string]any{"type": "system", "id": id, "key": nil, "version": nil}, Actor: map[string]any{"type": "system", "id": nil, "on_behalf_of": nil},
		OccurredAt: r.cfg.Clock.Now().UTC(), ChainID: id, ChainRules: []uuid.UUID{}, Origin: map[string]any{"type": "scheduler", "ref_id": nil, "client": nil},
		Visibility: "internal", Audience: map[string]any{"internal": true}, Payload: body, IK: LagAlertType + ":" + id.String()})
	if err != nil {
		return err
	}
	topics := append([]string{}, ev.Topics...)
	sort.Strings(topics)
	_, err = sqlExec(ctx, tx, alertInsert, id, LagAlertType, "none:"+id.String(), topics, string(env), fmt.Sprintf("%s:%s", LagAlertType, id))
	return err
}

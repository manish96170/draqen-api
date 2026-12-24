package customers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// StoredHealthConfig is the row of customer_health_configs parsed; ID is nil and Version 0 for a workspace that never saved one.
type StoredHealthConfig struct {
	ID     uuid.UUID
	Config HealthConfig
	// Raw columns as stored, for the GET projection.
	ParamsRaw []byte
}

func lockHealth(ctx context.Context, q db.Querier, ws uuid.UUID, shared bool) error {
	key := "customers.health:" + ws.String()
	if shared {
		_, err := q.Exec(ctx, sqlHealthLockShared, key)
		return err
	}
	_, err := q.Exec(ctx, sqlHealthLock, key)
	return err
}

// loadHealthConfig reads the configuration; an absent row is the disabled defaults.
func loadHealthConfig(ctx context.Context, q db.Querier, ws uuid.UUID) (StoredHealthConfig, error) {
	out := StoredHealthConfig{Config: DefaultHealthConfig()}
	out.ParamsRaw = canonParams(out.Config.Params)
	var w, b, p string
	err := q.QueryRow(ctx, sqlHealthCfg, ws).Scan(&out.ID, &out.Config.Enabled, &out.Config.WindowDays, &w, &b, &p, &out.Config.Cron, &out.Config.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err = parseStored(&out.Config, w, b, p); err != nil {
		return out, err
	}
	out.ParamsRaw = []byte(p)
	return out, nil
}

func parseStored(c *HealthConfig, w, b, p string) error {
	dec := json.NewDecoder(bytes.NewReader([]byte(w)))
	dec.UseNumber()
	var wm map[string]json.Number
	if err := dec.Decode(&wm); err != nil {
		return err
	}
	for i, n := range SignalNames {
		if v, ok := wm[n]; ok {
			c.Weights[i] = ratOf(string(v))
		}
	}
	var bb HealthBandsInput
	if err := json.Unmarshal([]byte(b), &bb); err != nil {
		return err
	}
	c.Bands = HealthBands(bb)
	return parseParams(json.RawMessage(p), &c.Params)
}

func saveHealthConfig(ctx context.Context, q db.Querier, ws, id uuid.UUID, d healthDraft) (uuid.UUID, int, error) {
	var gotID uuid.UUID
	var v int
	err := q.QueryRow(ctx, sqlHealthCfgUpsert, id, ws, d.cfg.Enabled, d.cfg.WindowDays, string(d.weights), string(d.bands), string(d.paramsRaw), d.cfg.Cron).Scan(&gotID, &v)
	return gotID, v, err
}

// HealthRow is a locked customer of a page with its state AT LOCK TIME.
type HealthRow struct {
	ID        uuid.UUID
	Slug      string
	Version   int
	OwnerID   *uuid.UUID
	Score     *int
	Band      *string
	Revision  int64
	Scoreable bool
	HasHealth bool
}

// lockPage is the ONLY row-lock statement of a page. skipped are the page ids that were not returned and still exist (locked by others).
func lockPage(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (rows []HealthRow, skipped []uuid.UUID, err error) {
	rs, err := q.Query(ctx, sqlHealthLockPage, ws, ids)
	if err != nil {
		return nil, nil, err
	}
	have := map[uuid.UUID]bool{}
	for rs.Next() {
		var r HealthRow
		if err = rs.Scan(&r.ID, &r.Slug, &r.Version, &r.OwnerID, &r.Score, &r.Band, &r.Revision, &r.Scoreable, &r.HasHealth); err != nil {
			rs.Close()
			return nil, nil, err
		}
		rows = append(rows, r)
		have[r.ID] = true
	}
	rs.Close()
	if err = rs.Err(); err != nil {
		return nil, nil, err
	}
	var missing []uuid.UUID
	for _, id := range ids {
		if !have[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return rows, nil, nil
	}
	if skipped, err = uuidsOf(ctx, q, sqlHealthExisting, ws, missing); err != nil {
		return nil, nil, err
	}
	return rows, skipped, nil
}

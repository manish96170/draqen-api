package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/translation"
)

// ErrBatch is returned when a call carries more than translation.MaxBatch keys or entries.
var ErrBatch = errors.New("translation store: batch too large")

// PgCache implements translation.CacheStore over translation_cache with the app role: every call is one tenant transaction (RLS).
type PgCache struct{ db db.DB }

var _ translation.CacheStore = (*PgCache)(nil)

func NewPgCache(d db.DB) (*PgCache, error) {
	if d == nil {
		return nil, errors.New("translation store: PgCache needs a DB")
	}
	return &PgCache{db: d}, nil
}

func keySlices(keys [][32]byte) [][]byte {
	out := make([][]byte, len(keys))
	for i := range keys {
		out[i] = keys[i][:]
	}
	return out
}

func (c *PgCache) GetMany(ctx context.Context, ws uuid.UUID, keys [][32]byte, idleDays int) (map[[32]byte]translation.CacheEntry, error) {
	if len(keys) > translation.MaxBatch {
		return nil, ErrBatch
	}
	out := map[[32]byte]translation.CacheEntry{}
	err := c.db.WithTx(ctx, db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, sqlCacheGet, ws, keySlices(keys), idleDays)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			e, err := scanEntry(rows)
			if err != nil {
				return err
			}
			out[e.Key] = e
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func scanEntry(rows pgx.Rows) (translation.CacheEntry, error) {
	var e translation.CacheEntry
	var key, terms, vers []byte
	err := rows.Scan(&key, &e.SourceLang, &e.TargetLang, &e.Provider, &e.TranslatedText, &terms, &vers, &e.GlossaryApplied, &e.SegmentKind, &e.Chars)
	if err != nil {
		return e, err
	}
	copy(e.Key[:], key)
	e.AppliedTerms = terms
	if err := json.Unmarshal(vers, &e.GlossaryVersions); err != nil {
		return e, err
	}
	return e, nil
}

func (c *PgCache) Touch(ctx context.Context, ws uuid.UUID, hits map[[32]byte]int) error {
	if len(hits) > translation.MaxBatch {
		return ErrBatch
	}
	keys, ns := make([][]byte, 0, len(hits)), make([]int, 0, len(hits))
	for k, n := range hits {
		keys, ns = append(keys, append([]byte(nil), k[:]...)), append(ns, n)
	}
	return c.db.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, sqlCacheTouch, ws, keys, ns)
		return err
	})
}

func (c *PgCache) Purge(ctx context.Context, ws uuid.UUID, idleDays, limit int) (int, error) {
	if idleDays < 0 || limit <= 0 {
		return 0, translation.ErrBadPurge
	}
	n := 0
	err := c.db.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		tag, err := tx.Exec(ctx, sqlCachePurge, ws, idleDays, limit)
		n = int(tag.RowsAffected())
		return err
	})
	return n, err
}

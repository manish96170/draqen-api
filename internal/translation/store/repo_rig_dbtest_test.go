//go:build dbtest

package store_test

import (
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/store"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var (
	bg    = context.Background()
	wsA   = uuid.MustParse("0000000a-0000-4000-8000-000000000001")
	wsB   = uuid.MustParse("0000000b-0000-4000-8000-000000000002")
	month = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
)

func openDB(t *testing.T) db.DB {
	t.Helper()
	d := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: d.DSN(), PoolMax: 12, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

func key(i int) [32]byte {
	var b [32]byte
	binary.BigEndian.PutUint32(b[:], uint32(i))
	return b
}

func entry(i int, applied bool, text string) translation.CacheEntry {
	return translation.CacheEntry{Key: key(i), SourceLang: "en", TargetLang: "es", Provider: "p1", TranslatedText: text,
		AppliedTerms: []byte(`[{"entry_id":"e1","count":2}]`), GlossaryVersions: map[string]int{"g1": 4}, GlossaryApplied: applied,
		SegmentKind: translation.KindRun, Chars: len(text)}
}

// scalar runs one query as the tenant (RLS applies) and returns its single int.
func scalar(t *testing.T, h db.DB, ws uuid.UUID, q string, args ...any) int64 {
	t.Helper()
	var n int64
	err := h.WithTx(bg, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, q, args...).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func exec(t *testing.T, h db.DB, ws uuid.UUID, q string, args ...any) {
	t.Helper()
	err := h.WithTx(bg, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, q, args...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func newPgCache(t *testing.T) (*store.PgCache, db.DB) {
	t.Helper()
	h := openDB(t)
	c, err := store.NewPgCache(h)
	if err != nil {
		t.Fatal(err)
	}
	return c, h
}

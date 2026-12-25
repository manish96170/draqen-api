//go:build dbtest

package cycles_test

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestCursorTamperAndForeignRejected(t *testing.T) {
	r := newRig(t, "g")
	for i := 1; i <= 4; i++ {
		r.insert(t, r.team, i, i*5, 4, 1)
	}
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		pg, err := r.store.List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, First: 2})
		if err != nil || !pg.HasNext {
			t.Fatal(err)
		}
		raw, _ := base64.RawURLEncoding.DecodeString(pg.EndCursor)
		mod := append([]byte(nil), raw...)
		mod[20] ^= 1
		forged := append(append([]byte(nil), raw[:9]...), []byte(`{"s":"2000-01-01T00:00:00Z","i":"`+uuid.New().String()+`"}`)...)
		forged = append(forged, raw[len(raw)-32:]...)
		cases := map[string]cycles.ListQuery{
			"modified":    {TeamID: r.team, After: base64.RawURLEncoding.EncodeToString(mod)},
			"re-encoded":  {TeamID: r.team, After: base64.RawURLEncoding.EncodeToString(forged)},
			"truncated":   {TeamID: r.team, After: pg.EndCursor[:len(pg.EndCursor)-3]},
			"other team":  {TeamID: r.team2, After: pg.EndCursor},
			"other order": {TeamID: r.team, After: pg.EndCursor, Order: cycles.OrderStartsAsc},
		}
		for n, in := range cases {
			if _, err := r.store.List(ctx, q, r.ws, in); !errors.Is(err, cycles.ErrBadCursor) {
				t.Errorf("%s: %v", n, err)
			}
		}
		if _, err := r.store.List(ctx, q, id("otherws"), cycles.ListQuery{TeamID: r.team, After: pg.EndCursor}); !errors.Is(err, cycles.ErrBadCursor) {
			t.Errorf("other workspace: %v", err)
		}
		if _, err := (cycles.PgStore{Ring: ringOf(t, testKey2, testKey)}).List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, After: pg.EndCursor}); err != nil {
			t.Errorf("after rotation (old key kept): %v", err)
		}
		if _, err := (cycles.PgStore{Ring: ringOf(t, testKey2)}).List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, After: pg.EndCursor}); !errors.Is(err, cycles.ErrBadCursor) {
			t.Errorf("old key removed: %v", err)
		}
		if _, err := (cycles.PgStore{}).List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team}); !errors.Is(err, cycles.ErrNoCursorKey) {
			t.Errorf("no key: %v", err)
		}
		return nil
	})
}

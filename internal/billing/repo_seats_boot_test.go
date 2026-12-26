package billing

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type loginQ struct {
	db.Querier
	cur, sess string
	err       error
}

type loginRow struct{ q loginQ }

func (r loginRow) Scan(d ...any) error {
	if r.q.err != nil {
		return r.q.err
	}
	*(d[0].(*string)), *(d[1].(*string)) = r.q.cur, r.q.sess
	return nil
}

func (q loginQ) QueryRow(context.Context, string, ...any) pgx.Row { return loginRow{q} }

func TestNewPgSeatStoreCheckedFailsClosed(t *testing.T) {
	cases := []struct {
		name string
		q    loginQ
		ok   bool
	}{
		{"worker", loginQ{cur: "draqen_worker", sess: "draqen_worker"}, true},
		{"app", loginQ{cur: "draqen_app", sess: "draqen_app"}, false},
		{"set role", loginQ{cur: "draqen_worker", sess: "draqen_app"}, false},
		{"session only", loginQ{cur: "draqen_app", sess: "draqen_worker"}, false},
		{"read error", loginQ{err: errors.New("x")}, false},
	}
	for _, c := range cases {
		_, err := NewPgSeatStoreChecked(context.Background(), c.q)
		if c.ok != (err == nil) || (!c.ok && !errors.Is(err, ErrSeatStoreLogin)) {
			t.Errorf("%s: err=%v", c.name, err)
		}
	}
}

func TestNewPgSeatStoreCheckedNilQuerier(t *testing.T) {
	if _, err := NewPgSeatStoreChecked(context.Background(), nil); !errors.Is(err, ErrSeatStoreLogin) {
		t.Fatalf("err=%v", err)
	}
}

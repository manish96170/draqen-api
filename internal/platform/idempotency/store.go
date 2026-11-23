package idempotency

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const (
	defaultLease = 30 * time.Second
	keyTTL       = 24 * time.Hour
	maxBody      = 64 << 10
	lockNotAvail = "55P03"
)

type store struct {
	db    db.DB
	clk   clock.Clock
	lease time.Duration
}

// NewPostgres is the idempotency_keys store (06 9.4) with the lease columns claimed_until and generation. Time comes from clk (a fake clock
// drives lease and 24 h expiry in tests). A nil db or clock, or a negative lease, panics at boot: a store that cannot work must not mount.
func NewPostgres(d db.DB, clk clock.Clock, opts Options) Store {
	if d == nil || clk == nil || opts.Lease < 0 {
		panic("idempotency: NewPostgres needs a db, a clock and a lease >= 0")
	}
	if opts.Lease == 0 {
		opts.Lease = defaultLease
	}
	return &store{db: d, clk: clk, lease: opts.Lease}
}

func conflict(code apperr.Code) *apperr.Error {
	e := apperr.New(code, "")
	if code == apperr.CodeRequestInProgress {
		e.Retry = time.Second
	}
	return e
}

func (s *store) tx(ctx context.Context, ws [16]byte, fn func(context.Context, db.Tx) error) error {
	err := s.db.WithTx(ctx, db.TxOptions{Workspace: ws}, fn)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == lockNotAvail {
		return conflict(apperr.CodeRequestInProgress)
	}
	return err
}

func (s *store) Begin(ctx context.Context, k Key, requestHash []byte) (Handle, error) {
	if !validKey(k) || len(requestHash) == 0 {
		return Handle{}, apperr.New(apperr.CodeValidationFailed, "")
	}
	var actor [16]byte
	if a, ok := reqctx.ActorFrom(ctx); ok {
		actor = a.UserID
	}
	var h Handle
	err := s.tx(ctx, k.Workspace, func(ctx context.Context, tx db.Tx) error {
		var err error
		h, err = s.begin(ctx, tx, k, requestHash, actor)
		return err
	})
	if err != nil {
		return Handle{}, err
	}
	return h, nil
}

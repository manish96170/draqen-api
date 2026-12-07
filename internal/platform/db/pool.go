package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrClosed is returned by every operation after Close.
var ErrClosed = errors.New("db: closed")

type poolStat struct{ Idle, InUse, Max int32 }

// pool is the only seam over pgxpool: the real implementation is lazy, tests inject fakes. A pool never leaves this package.
type pool interface {
	begin(ctx context.Context, o pgx.TxOptions) (pgx.Tx, error)
	querier(ctx context.Context) (Querier, error)
	ping(ctx context.Context) error
	stat() poolStat
	close()
}

// lazyPool creates the pgxpool on first use, so Open never dials (also with PoolMin > 0, which would dial in the background).
type lazyPool struct {
	cfg    *pgxpool.Config
	mu     sync.Mutex
	p      *pgxpool.Pool
	closed bool
}

func (l *lazyPool) get() (*pgxpool.Pool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, ErrClosed
	}
	if l.p == nil {
		p, err := pgxpool.NewWithConfig(context.Background(), l.cfg)
		if err != nil {
			return nil, errors.New("db: pool creation failed")
		}
		l.p = p
	}
	return l.p, nil
}

func (l *lazyPool) begin(ctx context.Context, o pgx.TxOptions) (pgx.Tx, error) {
	p, err := l.get()
	if err != nil {
		return nil, err
	}
	tx, err := p.BeginTx(ctx, o)
	return tx, sanitize(err)
}

func (l *lazyPool) querier(context.Context) (Querier, error) {
	p, err := l.get()
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (l *lazyPool) ping(ctx context.Context) error {
	p, err := l.get()
	if err != nil {
		return err
	}
	return sanitize(p.Ping(ctx))
}

func (l *lazyPool) stat() poolStat {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.p == nil {
		return poolStat{Max: l.cfg.MaxConns}
	}
	s := l.p.Stat()
	return poolStat{Idle: s.IdleConns(), InUse: s.AcquiredConns(), Max: s.MaxConns()}
}

func (l *lazyPool) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.p != nil {
		l.p.Close()
	}
}

// ConnectError hides the DSN parts (host, user, database) that pgx puts into its connect error text; Unwrap keeps the cause for errors.Is.
type ConnectError struct{ cause error }

func (e *ConnectError) Error() string { return "db: connection failed" }
func (e *ConnectError) Unwrap() error { return e.cause }

func sanitize(err error) error {
	var ce *pgconn.ConnectError
	if errors.As(err, &ce) {
		return &ConnectError{cause: ce.Unwrap()}
	}
	return err
}

func hostPooled(host string) bool {
	h := strings.ToLower(host)
	return strings.Contains(h, "-pooler") || strings.Contains(h, ".proxy-") || strings.Contains(h, "pgbouncer")
}

var sessionParams = []string{"statement_timeout", "lock_timeout", "idle_in_transaction_session_timeout", "search_path", "role", "session_authorization", "options"}

// buildPoolConfig applies the mode table to one DSN. It parses but never dials; errors name the role, never the DSN.
func buildPoolConfig(c Config, dsn string, r Role) (*pgxpool.Config, error) {
	if r != RoleMigrate { // before the parse: pgx would read the libpq environment while parsing
		if err := CheckLibpqEnv(envLookup); err != nil {
			return nil, err
		}
	}
	pc, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("db: %s DSN is invalid (details withheld)", r)
	}
	cc := pc.ConnConfig
	if r != RoleMigrate {
		if err := checkOwnCredentials(dsn, &cc.Config, r); err != nil {
			return nil, err
		}
	}
	for _, k := range sessionParams {
		if _, bad := cc.RuntimeParams[k]; bad {
			return nil, fmt.Errorf("db: %s DSN sets session state %q; context and timeouts travel per transaction only", r, k)
		}
	}
	if err := checkTLS(c.Mode, r, &cc.Config); err != nil {
		return nil, err
	}
	if r == RoleMigrate && hostPooled(cc.Host) {
		return nil, errors.New("db: migrate DSN must be a direct connection, not a pooler or proxy host")
	}
	cc.DefaultQueryExecMode = execModeFor(c.Mode, hostPooled(cc.Host))
	if r == RoleMigrate {
		cc.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	}
	cc.ConnectTimeout = c.ConnectTimeout
	if r != RoleMigrate {
		pc.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error { return checkSession(ctx, conn, r) }
	}
	pc.MaxConns, pc.MinConns = c.PoolMax, c.PoolMin
	pc.MaxConnLifetime, pc.MaxConnIdleTime = c.ConnMaxLife, c.ConnMaxIdle
	return pc, nil
}

// checkTLS: neon, rds-proxy and rds need TLS (require or stronger), rds needs verify-full; pg is unrestricted (local containers).
func checkTLS(m Mode, r Role, cc *pgconn.Config) error {
	if m == ModePG || strings.HasPrefix(cc.Host, "/") {
		return nil
	}
	if cc.TLSConfig == nil || len(cc.Fallbacks) > 0 && cc.Fallbacks[0].TLSConfig == nil {
		return fmt.Errorf("db: %s DSN needs sslmode=require or stronger in mode %s", r, m)
	}
	if m == ModeRDS && cc.TLSConfig.InsecureSkipVerify {
		return fmt.Errorf("db: %s DSN needs sslmode=verify-full in mode rds", r)
	}
	return nil
}

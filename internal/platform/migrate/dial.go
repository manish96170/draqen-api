package migrate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Dial opens the one direct connection of a migration run from the draqen_migrate DSN (never a request pool). It refuses a
// pooler or proxy host (session locks and DDL need a direct connection), session state in the DSN, plain-text TCP to a
// remote host, and a session that runs as a request-serving role. Errors never contain the DSN.
func Dial(ctx context.Context, dsn string, stmt, lockTimeout time.Duration, extraRoles ...string) (*pgx.Conn, error) {
	if stmt <= 0 || lockTimeout <= 0 {
		return nil, errors.New("migrate: statement and lock timeouts must be positive")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("migrate: DSN is invalid (details withheld)")
	}
	if err := CheckDSN(cfg); err != nil {
		return nil, err
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	if cfg.ConnectTimeout == 0 {
		cfg.ConnectTimeout = 15 * time.Second
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("migrate: connection failed (details withheld)")
	}
	var cur, sess string
	err = conn.QueryRow(ctx, `SELECT current_user, session_user`).Scan(&cur, &sess)
	if err == nil {
		err = CheckRole(cur, sess, extraRoles...)
	}
	if err == nil {
		_, err = conn.Exec(ctx, fmt.Sprintf(`SET statement_timeout = %d; SET lock_timeout = %d`, stmt.Milliseconds(), lockTimeout.Milliseconds()))
	}
	if err != nil {
		_ = conn.Close(context.WithoutCancel(ctx))
		if errors.Is(err, ErrRole) {
			return nil, err
		}
		return nil, errors.New("migrate: session setup failed (details withheld)")
	}
	return conn, nil
}

// ErrRole: the connection does not run as an approved migration identity.
var ErrRole = errors.New("migrate: DSN role is not an approved migration identity (draqen_migrate or draqen_owner)")

// ApprovedRoles are the only identities that may run migrations: draqen_migrate (DEC-1, data-model/01 4.5, F00) and
// draqen_owner (the Neon project owner role of ADR-011 and F27). Both current_user and session_user must be one of them
// or one of the extra roles a caller names explicitly (a disposable test database).
var ApprovedRoles = []string{"draqen_migrate", "draqen_owner"}

// CheckRole accepts only an approved migration identity for both the current and the session user.
func CheckRole(current, session string, extra ...string) error {
	ok := append(append([]string{}, ApprovedRoles...), extra...)
	for _, r := range []string{current, session} {
		if !slices.Contains(ok, r) {
			return ErrRole
		}
	}
	return nil
}

// CheckDSN applies the host and parameter rules of Dial to a parsed config.
func CheckDSN(cfg *pgx.ConnConfig) error {
	h := strings.ToLower(cfg.Host)
	if strings.Contains(h, "-pooler") || strings.Contains(h, ".proxy-") || strings.Contains(h, "pgbouncer") {
		return errors.New("migrate: DSN must be a direct connection, not a pooler or proxy host")
	}
	for _, k := range []string{"search_path", "role", "session_authorization", "options", "statement_timeout", "lock_timeout"} {
		if _, bad := cfg.RuntimeParams[k]; bad {
			return fmt.Errorf("migrate: DSN sets session state %q", k)
		}
	}
	local := strings.HasPrefix(h, "/") || h == "localhost" || h == "127.0.0.1" || h == "::1" || h == ""
	plain := cfg.TLSConfig == nil
	for _, fb := range cfg.Fallbacks {
		plain = plain || fb.TLSConfig == nil
	}
	if !local && plain {
		return errors.New("migrate: DSN to a remote host needs sslmode=require or stronger")
	}
	return nil
}

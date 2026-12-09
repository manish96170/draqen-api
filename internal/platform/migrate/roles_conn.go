package migrate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const rolesLockSQL = `SELECT pg_try_advisory_lock(hashtext('draqen-roles-bootstrap'))`

// dialBootstrap opens the one direct connection of the bootstrap principal. The host and DSN rules are those of Dial; the identity rule differs: the
// principal must manage roles (CREATEROLE or superuser) and must not be a request-serving or privileged-mode draqen role.
func dialBootstrap(ctx context.Context, dsn string) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, rolesErr("dsn", "DB_BOOTSTRAP_DSN is invalid (details withheld)", nil)
	}
	if err := CheckDSN(cfg); err != nil {
		return nil, rolesErr("dsn", strings.TrimPrefix(err.Error(), "migrate: "), nil)
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	if cfg.ConnectTimeout == 0 {
		cfg.ConnectTimeout = 15 * time.Second
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, rolesErr("connect", "connection failed (details withheld)", nil)
	}
	if err := checkPrincipal(ctx, conn); err != nil {
		_ = conn.Close(context.WithoutCancel(ctx))
		return nil, err
	}
	return conn, nil
}

// principalProblem is the identity rule of the bootstrap, apart from the connection so it can be tested alone. CheckDSN already refuses role= and
// options= in the DSN; the cur != sess test is the second layer for a session that changed identity by other means (a pooler, a connection-level
// default), and is kept because the first layer cannot see it.
func principalProblem(cur, sess string, super, createRole bool) string {
	switch {
	case cur != sess:
		return "the session runs under SET ROLE or SET SESSION AUTHORIZATION"
	case strings.HasPrefix(cur, "draqen_") && cur != "draqen_owner" && cur != "draqen_migrate":
		return "a draqen runtime or privileged-mode role cannot run the bootstrap"
	case !super && !createRole:
		return "the bootstrap principal must have CREATEROLE"
	}
	return ""
}

func checkPrincipal(ctx context.Context, c *pgx.Conn) error {
	var cur, sess string
	var super, createRole bool
	err := c.QueryRow(ctx, `SELECT r.rolname, session_user::text, r.rolsuper, r.rolcreaterole FROM pg_roles r WHERE r.rolname = current_user`).Scan(&cur, &sess, &super, &createRole)
	if err != nil {
		return rolesErr("principal", "the session identity cannot be read", nil)
	}
	if msg := principalProblem(cur, sess, super, createRole); msg != "" {
		return rolesErr("principal", msg, nil)
	}
	_, err = c.Exec(ctx, `SET statement_timeout = 300000; SET lock_timeout = 30000`)
	if err != nil {
		return rolesErr("principal", "session setup failed", nil)
	}
	return nil
}

// lockRoles serialises two deployments with a session advisory lock of its own (the migrate lock is taken later by Up on another connection).
func lockRoles(ctx context.Context, c *pgx.Conn, wait time.Duration) (func(), error) {
	if wait <= 0 {
		wait = DefaultLockWait
	}
	const poll = 200 * time.Millisecond
	for tries := int(wait/poll) + 1; ; tries-- {
		var ok bool
		if err := c.QueryRow(ctx, rolesLockSQL).Scan(&ok); err != nil {
			return nil, rolesErr("lock", "the advisory lock cannot be queried", nil)
		}
		if ok {
			return func() {
				cx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				defer cancel()
				_, _ = c.Exec(cx, `SELECT pg_advisory_unlock(hashtext('draqen-roles-bootstrap'))`)
			}, nil
		}
		if tries <= 1 {
			return nil, rolesErr("lock", "the advisory lock is held by another bootstrap", ErrLockTimeout)
		}
		if err := sleepCtx(ctx, poll); err != nil {
			return nil, err
		}
	}
}

// runScript runs deploy/sql/draqen_roles.sql. Only a message raised by the script itself (prefix "draqen_roles:", role names only) is shown.
func runScript(ctx context.Context, c *pgx.Conn, script string) error {
	_, err := c.Exec(ctx, script)
	if err == nil {
		return nil
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		if strings.HasPrefix(pe.Message, "draqen_roles:") {
			return rolesErr("script", fmt.Sprintf("%s (sqlstate %s)", pe.Message, pe.Code), nil)
		}
		return rolesErr("script", "the roles script failed (sqlstate "+pe.Code+")", nil)
	}
	return rolesErr("script", "the roles script failed (details withheld)", nil)
}

// setPasswords applies the verifiers in one transaction. The role comes from the fixed set and is quoted as an identifier; the verifier passed a strict
// pattern (base64 and `$:`), so the literal needs no escaping.
func setPasswords(ctx context.Context, c *pgx.Conn, vs []roleVerifier) error {
	if len(vs) == 0 {
		return nil
	}
	tx, err := c.Begin(ctx)
	if err != nil {
		return rolesErr("password", "a transaction cannot start", nil)
	}
	for _, v := range vs {
		if !isLoginRole(v.role) || !verifierPattern.MatchString(v.verifier) {
			_ = tx.Rollback(context.WithoutCancel(ctx))
			return rolesErr("password", "an invalid role or verifier was refused", nil)
		}
		if _, err := tx.Exec(ctx, "ALTER ROLE "+pgx.Identifier{v.role}.Sanitize()+" PASSWORD '"+v.verifier+"'"); err != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
			var pe *pgconn.PgError
			if errors.As(err, &pe) {
				return rolesErr("password", "role "+v.role+" cannot be altered (sqlstate "+pe.Code+")", nil)
			}
			return rolesErr("password", "role "+v.role+" cannot be altered", nil)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return rolesErr("password", "the credentials were not committed", nil)
	}
	return nil
}

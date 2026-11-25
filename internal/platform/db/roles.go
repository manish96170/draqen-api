package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ErrRoleViolation: a runtime role can bypass RLS or the pool's login is privileged or has the wrong identity; the pool must be refused
// (F00 2.2, DEC-1).
var ErrRoleViolation = errors.New("db: role check failed")

const rolesSQL = `SELECT r.rolname, r.rolbypassrls, r.rolsuper,
 EXISTS (SELECT 1 FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid WHERE m.member = r.oid AND g.rolname = 'neon_superuser')
 FROM pg_roles r WHERE r.rolname LIKE 'draqen\_%'`

type roleRow struct {
	name                    string
	bypass, super, neonSupr bool
}

// ownerRoles legitimately hold BYPASSRLS on Neon (the project creation role) and never serve requests; the per-connection check below
// refuses them on every request-serving pool, so the exemption cannot reach a request path.
var ownerRoles = map[string]bool{"draqen_owner": true, "draqen_migrate": true}

func roleViolations(rows []roleRow) []string {
	var v []string
	seenApp := false
	for _, r := range rows {
		seenApp = seenApp || r.name == "draqen_app"
		switch {
		case ownerRoles[r.name]:
		case r.bypass:
			v = append(v, r.name+" has BYPASSRLS")
		case r.super:
			v = append(v, r.name+" is a superuser")
		case r.name == "draqen_app" && r.neonSupr:
			v = append(v, r.name+" is a member of neon_superuser")
		}
	}
	if !seenApp {
		v = append(v, "draqen_app does not exist")
	}
	return v
}

// AssertRoles fails when a draqen_* role (owner roles excepted) has rolbypassrls or rolsuper, draqen_app is a member of neon_superuser,
// or draqen_app is missing. The DB runs it once per process before the first transaction (Open never dials); the identity of every
// physical connection is checked separately by checkSession.
func AssertRoles(ctx context.Context, q Querier) error {
	rows, err := q.Query(ctx, rolesSQL)
	if err != nil {
		return err
	}
	defer rows.Close()
	var all []roleRow
	for rows.Next() {
		var r roleRow
		if err := rows.Scan(&r.name, &r.bypass, &r.super, &r.neonSupr); err != nil {
			return err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if v := roleViolations(all); len(v) > 0 {
		return fmt.Errorf("%w: %s", ErrRoleViolation, strings.Join(v, "; "))
	}
	return nil
}

// sessionSQL describes the login of the connection itself: its privileges, whether it can become (member of) a bypass role, and whether
// it owns tables (an owner skips RLS unless FORCE is set on every table).
const sessionSQL = `SELECT r.rolname, session_user::text, r.rolsuper, r.rolbypassrls,
 EXISTS (SELECT 1 FROM pg_roles g WHERE g.oid <> r.oid AND (g.rolsuper OR g.rolbypassrls OR g.rolname = 'neon_superuser') AND pg_has_role(r.oid, g.oid, 'MEMBER')),
 EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
   WHERE c.relowner = r.oid AND c.relkind IN ('r', 'p') AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_toast%')
 FROM pg_roles r WHERE r.rolname = current_user`

var allowedLogins = map[Role][]string{
	RoleApp:    {"draqen_app", "draqen_worker"},
	RoleSystem: {"draqen_system"},
	RoleAuth:   {"draqen_auth", "draqen_authn"},
}

// checkSession fails closed on a connection whose login is not the expected unprivileged role of its pool.
func checkSession(ctx context.Context, q Querier, r Role) error {
	var name, session string
	var super, bypass, member, owns bool
	if err := q.QueryRow(ctx, sessionSQL).Scan(&name, &session, &super, &bypass, &member, &owns); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: login role not found", ErrRoleViolation)
		}
		return err
	}
	var v []string
	if !contains(allowedLogins[r], name) || session != name {
		v = append(v, fmt.Sprintf("%s pool connects as %q", r, name))
	}
	for _, f := range []struct {
		bad  bool
		what string
	}{{super, "is a superuser"}, {bypass, "has BYPASSRLS"}, {member, "can become a superuser or BYPASSRLS role"}, {owns, "owns tables"}} {
		if f.bad {
			v = append(v, "login role "+f.what)
		}
	}
	if len(v) > 0 {
		return fmt.Errorf("%w: %s", ErrRoleViolation, strings.Join(v, "; "))
	}
	return nil
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

// roleGraphExistsSQL and roleGraphSQL run the catalogue audit of the roles migration (ops.role_report, F00 U58) when it exists: an outsider's membership
// of a draqen role, a changed owner of a definer function or view and every other drift is reported. Two statements, because a statement that names
// ops.role_report does not even parse before the roles migration created the schema.
const (
	roleGraphExistsSQL = `SELECT to_regprocedure('ops.role_report(boolean)') IS NOT NULL`
	roleGraphSQL       = `SELECT ops.role_report(true)`
)

// AssertRoleGraph fails closed with ErrRoleViolation when ops.role_report lists a violation; before the roles migration is applied there is nothing to
// audit. It runs on every process start (a no-op migration run executes no SQL, so the migration cannot be the only guard).
func AssertRoleGraph(ctx context.Context, q Querier) error {
	var exists bool
	if err := q.QueryRow(ctx, roleGraphExistsSQL).Scan(&exists); err != nil || !exists {
		return err
	}
	var report string
	if err := q.QueryRow(ctx, roleGraphSQL).Scan(&report); err != nil {
		return err
	}
	if report != "" {
		return fmt.Errorf("%w: %s", ErrRoleViolation, report)
	}
	return nil
}

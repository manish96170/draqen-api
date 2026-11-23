package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// ErrRoleViolation: a runtime role can bypass RLS or the app role is privileged; the cold start must fail (F00 2.2, DEC-1).
var ErrRoleViolation = errors.New("db: role check failed")

const rolesSQL = `SELECT r.rolname, r.rolbypassrls, r.rolsuper,
 EXISTS (SELECT 1 FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid WHERE m.member = r.oid AND g.rolname = 'neon_superuser')
 FROM pg_roles r WHERE r.rolname LIKE 'draqen\_%'`

type roleRow struct {
	name                    string
	bypass, super, neonSupr bool
}

// ownerRoles legitimately hold BYPASSRLS on Neon (the project creation role) and never serve requests; every other draqen_* role must not.
var ownerRoles = map[string]bool{"draqen_owner": true, "draqen_migrate": true}

func roleViolations(rows []roleRow) []string {
	var v []string
	for _, r := range rows {
		switch {
		case r.bypass && !ownerRoles[r.name]:
			v = append(v, r.name+" has BYPASSRLS")
		case r.name == "draqen_app" && (r.super || r.neonSupr):
			v = append(v, r.name+" is superuser or neon_superuser")
		}
	}
	return v
}

// AssertRoles fails when any draqen_* role (owner roles excepted) has rolbypassrls, or draqen_app is a superuser or a member of
// neon_superuser. The DB runs it once per process before the first transaction (Open never dials).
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

type rolesCheck struct {
	mu   sync.Mutex
	done bool
	err  error
}

// ready runs AssertRoles once per process; a definitive answer (pass or violation) is cached, a transient error is retried next time.
func (d *impl) ready(ctx context.Context) error {
	if d.cfg.Profile == ProfileMigrate {
		return nil
	}
	r := &d.roles
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done {
		return r.err
	}
	q, err := d.primary.querier(ctx)
	if err == nil {
		err = sanitize(AssertRoles(ctx, q))
	}
	if err == nil || errors.Is(err, ErrRoleViolation) {
		r.done, r.err = true, err
	}
	return err
}

type probe struct{ d *impl }

func (d *impl) Prober() Prober { return probe{d} }

// Probe never returns an error or a DSN: an unreachable database is Reachable=false. MigrationHead is best effort (the table belongs to U06).
func (p probe) Probe(ctx context.Context) Status {
	d := p.d
	st := Status{Mode: d.cfg.Mode}
	pctx, cancel := context.WithTimeout(ctx, d.cfg.AcquireTimeout+d.cfg.ConnectTimeout)
	defer cancel()
	start := d.clk.Now()
	err := d.primary.ping(pctx)
	st.LatencyMS = d.clk.Now().Sub(start).Milliseconds()
	s := d.primary.stat()
	st.PoolIdle, st.PoolInUse, st.PoolMax = s.Idle, s.InUse, s.Max
	if err != nil {
		return st
	}
	st.Reachable = true
	q, err := d.primary.querier(pctx)
	if err != nil {
		return st
	}
	_ = q.QueryRow(pctx, `SELECT current_setting('server_version'), pg_is_in_recovery()`).Scan(&st.ServerVersion, &st.Replica)
	st.MigrationHead = migrationHead(pctx, q)
	return st
}

func migrationHead(ctx context.Context, q Querier) map[string]string {
	head := map[string]string{}
	rows, err := q.Query(ctx, `SELECT module, max(version)::text FROM platform.schema_migrations WHERE NOT dirty GROUP BY module`)
	if err != nil {
		return head
	}
	defer rows.Close()
	for rows.Next() {
		var m, v string
		if rows.Scan(&m, &v) == nil {
			head[m] = v
		}
	}
	return head
}

// Prober of the multi_db DB sums the router pool stats; Reachable means the router knows at least one pool (no dial happens).
func (d *routed) Prober() Prober { return routedProbe{d} }

type routedProbe struct{ d *routed }

func (p routedProbe) Probe(context.Context) Status {
	st := Status{Mode: p.d.mode}
	for _, s := range p.d.r.Stats() {
		st.Reachable = true
		st.PoolIdle += s.Idle
		st.PoolInUse += s.InUse
		st.PoolMax += s.Open
	}
	return st
}

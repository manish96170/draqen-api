package db

import (
	"context"
)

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

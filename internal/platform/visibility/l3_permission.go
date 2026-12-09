package visibility

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

type frag func(b *sqlb.Builder) string

func (f frag) Write(b *sqlb.Builder) string { return f(b) }

func lit(s string) sqlb.Fragment { return frag(func(*sqlb.Builder) string { return s }) }

// colSQL renders cond over the column of c: directly, or inside an EXISTS over the link table with the constant workspace id.
func colSQL(c ColSpec, alias string, ws uuid.UUID, b *sqlb.Builder, cond func(col string) string) string {
	if c.Rel == nil {
		return cond(alias + "." + c.Local)
	}
	r := c.Rel
	return "EXISTS (SELECT 1 FROM " + r.Table + " r WHERE r.workspace_id = " + b.Arg(ws.String()) + "::uuid AND r." + r.On + " = " +
		alias + "." + r.Key + " AND " + cond("r."+r.Col) + ")"
}

func termFrag(t authz.Term, spec Spec, alias string, ws uuid.UUID, st *sets, deny bool) func(b *sqlb.Builder) string {
	c := spec.Cols[t.Col]
	if t.Kind == authz.TermUnset {
		return func(b *sqlb.Builder) string {
			return "NOT (" + colSQL(c, alias, ws, b, func(col string) string { return col + " IS NOT NULL" }) + ")"
		}
	}
	var cond func(col string, b *sqlb.Builder) string
	switch {
	case t.Kind == authz.TermIn && strsCol(t.Col):
		strs := t.Strs
		cond = func(col string, b *sqlb.Builder) string { return col + " = ANY(" + b.Arg(strs) + "::text[])" }
	case t.Kind == authz.TermIn:
		cond = st.in(t.IDs, ws)
	case strsCol(t.Col):
		v := t.Strs[0]
		cond = func(col string, b *sqlb.Builder) string { return col + " = " + b.Arg(v) + "::text" }
	default:
		v := t.IDs[0].String()
		cond = func(col string, b *sqlb.Builder) string { return col + " = " + b.Arg(v) + "::uuid" }
	}
	// A scope (kind In) on a NULL column simply does not match, so it is COALESCEd to FALSE; a condition (kind Is: same_customer, own_only;
	// status_category_in) on a NULL column stays unknown, which a deny counts as matched and an allow does not (the reading of authz.Can).
	wrap := t.Kind == authz.TermIn && c.Rel == nil && !strsCol(t.Col)
	ownerHalf := deny && t.Kind == authz.TermIs && t.Col == authz.ColAssignee
	return func(b *sqlb.Builder) string {
		out := colSQL(c, alias, ws, b, func(col string) string { return cond(col, b) })
		if ownerHalf {
			// own_only is unknown, not false, while the issue has no assignee (authz.Can): a deny must then count as matched.
			any := colSQL(c, alias, ws, b, func(string) string { return "TRUE" })
			return "CASE WHEN " + out + " THEN TRUE WHEN NOT " + any + " THEN NULL ELSE FALSE END"
		}
		if wrap {
			return "COALESCE(" + out + ", FALSE)"
		}
		return out
	}
}

func groupFrag(g []authz.Term, spec Spec, alias string, ws uuid.UUID, st *sets, deny bool) func(b *sqlb.Builder) string {
	fs := make([]func(*sqlb.Builder) string, len(g))
	for i, t := range g {
		fs[i] = termFrag(t, spec, alias, ws, st, deny)
	}
	return func(b *sqlb.Builder) string {
		parts := make([]string, len(fs))
		for i, f := range fs {
			parts[i] = f(b)
		}
		return strings.Join(parts, " AND ")
	}
}

func orFrag(gs [][]authz.Term, spec Spec, alias string, ws uuid.UUID, st *sets, deny bool) func(b *sqlb.Builder) string {
	fs := make([]func(*sqlb.Builder) string, len(gs))
	for i, g := range gs {
		fs[i] = groupFrag(g, spec, alias, ws, st, deny)
	}
	return func(b *sqlb.Builder) string {
		parts := make([]string, len(fs))
		for i, f := range fs {
			parts[i] = "(" + f(b) + ")"
		}
		return strings.Join(parts, " OR ")
	}
}

// predFrag renders L3 for the three-valued logic of SQL. A row is admitted only when the allow side is TRUE and the deny side is FALSE:
// a NULL column (unknown attribute) never admits through an allow and always counts as denied, the same fail-closed reading as authz.Can
// (an unknown attribute makes a deny condition match and an allow condition fail).
func predFrag(p pred, spec Spec, alias string, ws uuid.UUID, st *sets) sqlb.Fragment {
	if p.none {
		return lit("FALSE")
	}
	if p.allowAll() {
		return nil
	}
	allow := orFrag(p.allow, spec, alias, ws, st, false)
	var deny func(*sqlb.Builder) string
	if len(p.deny) > 0 {
		deny = orFrag(p.deny, spec, alias, ws, st, true)
	}
	return frag(func(b *sqlb.Builder) string {
		var parts []string
		if deny != nil {
			parts = append(parts, "("+deny(b)+") IS FALSE")
		}
		if len(p.allow) != 1 || len(p.allow[0]) != 0 {
			parts = append(parts, "("+allow(b)+")")
		}
		return strings.Join(parts, " AND ")
	})
}

type l3 struct{ reg *Registry }

// NewL3Permission is the canonical L3 provider for every entity of reg (nil: DefaultRegistry).
func NewL3Permission(reg *Registry) LayerProvider { return l3{orDefault(reg)} }

func orDefault(r *Registry) *Registry {
	if r == nil {
		return DefaultRegistry()
	}
	return r
}

func (l3) Layer() Layer         { return L3Permission }
func (l l3) Entities() []Entity { return l.reg.Entities() }

func (l3) Fragment(ctx context.Context, _ db.Querier, req Request, _ *authz.ActorSnapshot) (sqlb.Fragment, Meta, error) {
	sh, err := sharedFrom(ctx)
	if err != nil {
		return nil, Meta{}, err
	}
	f := predFrag(sh.pred, sh.spec, req.Alias, req.Actor.WorkspaceID, sh.sets)
	return f, Meta{Trivial: f == nil}, nil
}

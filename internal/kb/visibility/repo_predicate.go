package visibility

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// maxDepth is the category depth limit (RULE-15); the chain sub-select is unrolled this many levels.
const maxDepth = 3

// identRE restricts the caller alias; kbc<N> and s are used inside the predicate.
var identRE = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Article is the audience predicate for kb_articles rows under alias (F13 8.3): the row is published and live, its audience is
// readable by the viewer, an audience=customers row passes its own scopes, and every category on its chain is live and readable
// (and passes its own scopes when it is a customers category). Rows without category are readable by internal members only.
func Article(v Viewer, alias string) sqlb.Fragment {
	return frag(func(q *sqlb.Builder) string { return articleSQL(newCtx(q, v), alias) })
}

// Category is the same predicate for kb_categories rows under alias: the category and each ancestor are live and readable.
func Category(v Viewer, alias string) sqlb.Fragment {
	return frag(func(q *sqlb.Builder) string { return categorySQL(newCtx(q, v), alias) })
}

// Apply returns the Article predicate as SQL text and appends its arguments to q.
func Apply(q *sqlb.Builder, v Viewer, alias string) string { return Article(v, alias).Write(q) }

// ApplyCategory returns the Category predicate as SQL text and appends its arguments to q.
func ApplyCategory(q *sqlb.Builder, v Viewer, alias string) string {
	return Category(v, alias).Write(q)
}

type frag func(*sqlb.Builder) string

func (f frag) Write(b *sqlb.Builder) string { return f(b) }

// pctx binds the viewer's customer and tier once per Apply, so the placeholders are shared by every level of the chain.
type pctx struct {
	v          Viewer
	cls        class
	cust, tier string
}

func newCtx(q *sqlb.Builder, v Viewer) *pctx {
	c := &pctx{v: v, cls: v.class()}
	// RULE-3: a viewer without a customer id (stub, guest) sees only unscoped content, so a tier alone is never matched.
	if c.cls == classExternal && present(v.CustomerID) {
		c.cust = q.Arg(*v.CustomerID) + "::uuid"
		if present(v.TierID) {
			c.tier = q.Arg(*v.TierID) + "::uuid"
		}
	}
	return c
}

func present(id *uuid.UUID) bool { return id != nil && *id != uuid.Nil }

func ident(alias string) string {
	if !identRE.MatchString(alias) || strings.HasPrefix(alias, "kbc") || alias == "s" {
		panic("kb/visibility: invalid SQL alias " + alias)
	}
	return alias
}

func and(parts ...string) string {
	out := parts[:0:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, "("+p+")")
		}
	}
	return strings.Join(out, " AND ")
}

func articleSQL(c *pctx, a string) string {
	a = ident(a)
	chain := chainSQL(c, a+".workspace_id", a+".category_id", 1, a+".audience")
	if c.cls == classInternal {
		chain = a + ".category_id IS NULL OR " + chain
	}
	return and(a+".status = 'published'", a+".deleted_at IS NULL", audienceArm(c, a+".audience"),
		scopeGate(c, a, "article", a+".id"), chain)
}

func categorySQL(c *pctx, a string) string {
	a = ident(a)
	return and(rowOK(c, a, "category"), a+".parent_id IS NULL OR "+chainSQL(c, a+".workspace_id", a+".parent_id", 2, ""))
}

// audienceArm is the audience term of the matrix (F13 6): anonymous reads public, customers and guests add customers, internal
// members add internal only with kb.read.internal.
func audienceArm(c *pctx, col string) string {
	switch {
	case c.cls == classAnon:
		return col + " = 'public'"
	case c.v.CanSeeInternal():
		return col + " IN ('public', 'customers', 'internal')"
	}
	return col + " IN ('public', 'customers')"
}

// scopeGate applies kb_audience_scopes to audience=customers rows for customer and guest viewers; internal members ignore scopes.
func scopeGate(c *pctx, alias, target, id string) string {
	if c.cls != classExternal {
		return ""
	}
	where := fmt.Sprintf("s.workspace_id = %s.workspace_id AND s.target_type = '%s' AND s.target_id = %s", alias, target, id)
	match := []string{}
	if c.cust != "" {
		match = append(match, "(s.scope_type = 'customer' AND s.scope_id = "+c.cust+")")
	}
	if c.tier != "" {
		match = append(match, "(s.scope_type = 'tier' AND s.scope_id = "+c.tier+")")
	}
	sql := alias + ".audience <> 'customers' OR NOT EXISTS (SELECT 1 FROM kb_audience_scopes s WHERE " + where + ")"
	if len(match) > 0 {
		sql += " OR EXISTS (SELECT 1 FROM kb_audience_scopes s WHERE " + where + " AND (" + strings.Join(match, " OR ") + "))"
	}
	return sql
}

// rowOK is the per-category term: live, not archived for external readers, readable audience, own scopes.
func rowOK(c *pctx, cn, target string) string {
	arch := ""
	if c.cls != classInternal {
		arch = cn + ".archived_at IS NULL"
	}
	return and(cn+".deleted_at IS NULL", arch, audienceArm(c, cn+".audience"), scopeGate(c, cn, target, cn+".id"))
}

// chainSQL unrolls the category chain: level 1 is the article's category, each next level its parent. The schema does not bound the
// chain, so the last level must be a root (parent_id IS NULL): an over-depth or cyclic chain is not visible (fail closed). artAud is the
// audience column of the article (empty for a category): an external viewer (customer, guest, anonymous) never gets an article that is WIDER
// than a category of its chain (a public article in a customers category), the RULE-4 hierarchy read fail closed (KB-06 review P2-13).
func chainSQL(c *pctx, ws, id string, level int, artAud string) string {
	cn := fmt.Sprintf("kbc%d", level)
	up := cn + ".parent_id IS NULL"
	if level < maxDepth {
		up += " OR " + chainSQL(c, ws, cn+".parent_id", level+1, artAud)
	}
	narrow := ""
	if artAud != "" && c.cls != classInternal {
		narrow = artAud + " <> 'public' OR " + cn + ".audience = 'public'"
	}
	return "EXISTS (SELECT 1 FROM kb_categories " + cn + " WHERE " + cn + ".workspace_id = " + ws + " AND " + cn + ".id = " + id +
		" AND " + and(rowOK(c, cn, "category"), narrow, up) + ")"
}

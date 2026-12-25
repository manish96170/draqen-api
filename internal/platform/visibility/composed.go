package visibility

import (
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// Composed is the result of Compose. Its fields are unexported and only this package constructs it, so a caller cannot build a predicate
// that admits more rows than the composer decided. The zero value is a safe DENY: DenyAll is true and the predicate is FALSE.
type Composed struct {
	pred     Predicate
	deny     bool   // L3 plan is FALSE: the handler returns an empty page without querying
	override string // boolean expression aliased via_override (L1b), "" when not applicable
	hidden   func(b *sqlb.Builder) string
	layers   []Layer
}

// Predicate is workspace_id = ws AND deleted_at IS NULL AND the layers; callers add only their own filters, through Predicate().And.
func (c Composed) Predicate() Predicate { return c.pred }

// DenyAll is true for a zero Composed and when the L3 plan is FALSE.
func (c Composed) DenyAll() bool { return c.deny || isNil(c.pred.core) }

func (c Composed) OverrideCol() string { return c.override }

func (c Composed) HiddenCount() func(b *sqlb.Builder) string { return c.hidden }

// Layers is a copy of the layers that contributed to the predicate (a layer that declared itself trivial counts), in composition order.
func (c Composed) Layers() []Layer { return slices.Clone(c.layers) }

// HasLayer reports whether l contributed, so a consumer can assert the L1 team layer.
func (c Composed) HasLayer(l Layer) bool { return slices.Contains(c.layers, l) }

// And is Predicate().And(f): the composed predicate AND f, see Predicate.And.
func (c Composed) And(f sqlb.Fragment) Predicate { return c.pred.And(f) }

func newComposed(where sqlb.Fragment, layers []Layer, override string) Composed {
	return Composed{pred: Predicate{core: where}, override: override, layers: slices.Clone(layers)}
}

func denied(pinned bool) Composed {
	return Composed{pred: Predicate{core: lit("FALSE")}, deny: !pinned}
}

// TestOnlyDeny is a deny-all Composed for tests of other packages. Only test files and internal/platform/testkit may call TestOnly*
// (tools/lint/visibilitytestonly).
func TestOnlyDeny() Composed { return denied(false) }

// TestOnlyWorkspace is a Composed that admits the live rows of workspace ws in the table aliased alias (a bound uuid argument, never
// caller text). An alias that is not a plain identifier gives deny-all.
func TestOnlyWorkspace(ws uuid.UUID, alias string) Composed { return testWorkspace(ws, alias, "") }

// TestOnlyWorkspaceNoLevel is TestOnlyWorkspace that also excludes rows carrying a security level.
func TestOnlyWorkspaceNoLevel(ws uuid.UUID, alias string) Composed {
	return testWorkspace(ws, alias, " AND "+alias+".security_level_id IS NULL")
}

func testWorkspace(ws uuid.UUID, alias, more string) Composed {
	if ws == uuid.Nil || !ident.MatchString(alias) {
		return denied(false)
	}
	f := frag(func(b *sqlb.Builder) string {
		return alias + ".workspace_id = " + b.Arg(ws) + " AND " + alias + ".deleted_at IS NULL" + more
	})
	return newComposed(f, nil, "")
}

// teamLayerGuard is the L1 mandatory rule: for an entity with a team column, every actor except an owner (ActorSnapshot.IsOwner, never a
// view-as request) must have the L1 team layer in the applied list. required() already refuses a missing provider; this refuses a
// Composed that would be built without the layer whatever the provider wiring says (fail closed).
func teamLayerGuard(s Spec, ac *ActorContext, applied []Layer) error {
	if !hasCol(s, authz.ColTeam) || slices.Contains(applied, L1Teams) {
		return nil
	}
	if ac != nil && ac.Snap != nil && ac.Snap.IsOwner && ac.Admin == nil {
		return nil
	}
	return ErrNoTeamLayer
}

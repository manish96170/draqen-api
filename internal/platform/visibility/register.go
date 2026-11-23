package visibility

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"sort"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// EntitiesYAML is the x-visibility registry read by tools/lint/visibilitylint (format version 1).
//
//go:embed entities.yaml
var EntitiesYAML []byte

var ident = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// ErrBadSpec is returned by Registry.Add; a spec that fails validation is never registered.
var ErrBadSpec = errors.New("visibility: invalid entity spec")

// Rel reaches a column through a link table: EXISTS (SELECT 1 FROM Table r WHERE r.workspace_id = $ws AND r.On = alias.Key AND r.Col ...).
type Rel struct{ Table, Key, On, Col string }

// ColSpec maps a logical column to the entity: a direct column (Local) or a Rel. A logical column with no ColSpec cannot be expressed.
type ColSpec struct {
	Local string
	Rel   *Rel
}

// L2Kind selects the customer and guest arm of the member-type layer; L2None means customers and guests see nothing of the entity.
type L2Kind int

const (
	L2None L2Kind = iota
	L2Issue
	L2Comment // internal flag false AND the parent issue passes the issue arm
	L2Self    // the customer's own row only
)

// Spec describes one entity table for the composer (additive, F00-U11: the spec names no Go type).
type Spec struct {
	Entity       Entity
	Atom         string
	Table        string
	Cols         map[authz.LogicalCol]ColSpec
	OrgCol       string // organization_id for L1c, "" when the entity has none
	Security     bool   // L1b is required (issue-bearing)
	L2           L2Kind
	IssueFK      string // L2Comment: the comment column holding the issue id
	VisCol       string // text column holding "external" or "internal" (comments), "" when none
	InternalAtom string // the atom that may read internal rows
}

func (s Spec) check() error {
	ids := []string{s.Table, s.OrgCol, s.IssueFK, s.VisCol}
	for _, c := range s.Cols {
		ids = append(ids, c.Local)
		if c.Rel != nil {
			ids = append(ids, c.Rel.Table, c.Rel.Key, c.Rel.On, c.Rel.Col)
		}
	}
	for _, id := range ids {
		if id != "" && !ident.MatchString(id) {
			return fmt.Errorf("%w: %q", ErrBadSpec, id)
		}
	}
	if s.Entity == "" || s.Atom == "" || s.Table == "" || (s.L2 == L2Comment && s.IssueFK == "") {
		return fmt.Errorf("%w: %s", ErrBadSpec, s.Entity)
	}
	return nil
}

// Registry is the entity table of a composer; the zero value is empty and every entity is unknown (denied).
type Registry struct{ m map[Entity]Spec }

func (r *Registry) Add(s Spec) error {
	if err := s.check(); err != nil {
		return err
	}
	if r.m == nil {
		r.m = map[Entity]Spec{}
	}
	r.m[s.Entity] = s
	return nil
}

func (r *Registry) Get(e Entity) (Spec, bool) { s, ok := r.m[e]; return s, ok }

// Entities lists the registered entities in order.
func (r *Registry) Entities() []Entity {
	out := make([]Entity, 0, len(r.m))
	for e := range r.m {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

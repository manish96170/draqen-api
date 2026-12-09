package authz

import (
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// AtomInfo is the catalogue row the engine needs (data-model 01 3.15). It is additive (no spec for the Go type, owner question):
// an atom whose row lacks MemberTypes or a valid APIScope, or whose Registry is not a Catalog, is unknown and denied.
type AtomInfo struct {
	ID                              string // catalogue id; the pattern id for dynamic families
	MemberTypes                     []string
	APIScope                        string // read, write, admin
	Entitlement, Audit, SettingGate string
	Baseline, Instance, Protected   bool
	Conditional                     ConditionalGate // additive (F00-U90); the zero value is no conditional gate
}

// Catalog is a Registry that also describes its atoms; a plain Registry (no metadata) denies every atom.
type Catalog interface {
	Registry
	Info(id string) (AtomInfo, bool)
}

// MapRegistry is an in-memory Catalog (tests and fakes).
type MapRegistry map[string]AtomInfo

func (m MapRegistry) Has(atom string) bool { _, ok := m[atom]; return ok }

func (m MapRegistry) Info(id string) (AtomInfo, bool) { a, ok := m[id]; return a, ok }

type family int

const (
	famStatic family = iota
	famFieldView
	famFieldEdit
	famTransition
)

type atomRef struct {
	fam      family
	field    string
	from, to uuid.UUID
	pattern  string
}

var fieldRe = regexp.MustCompile(`^field\.([a-z][a-z0-9_]{0,62}|\*)\.(view|edit)$`)

var staticRe = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`)

func statusPart(s string) (uuid.UUID, bool) {
	if s == "*" {
		return uuid.Nil, true
	}
	id, err := uuid.Parse(s)
	return id, err == nil && id != uuid.Nil
}

func parseAtom(atom string) (atomRef, bool) {
	if m := fieldRe.FindStringSubmatch(atom); m != nil {
		f := famFieldView
		if m[2] == "edit" {
			f = famFieldEdit
		}
		return atomRef{fam: f, field: m[1], pattern: "field.<key>." + m[2]}, true
	}
	if strings.HasPrefix(atom, "field.") {
		return atomRef{}, false
	}
	if strings.HasPrefix(atom, "workflow.transition.") {
		p := strings.Split(atom, ".")
		if len(p) != 4 {
			return atomRef{}, false
		}
		from, ok1 := statusPart(p[2])
		to, ok2 := statusPart(p[3])
		return atomRef{fam: famTransition, from: from, to: to, pattern: "workflow.transition.<from>.<to>"}, ok1 && ok2
	}
	return atomRef{pattern: atom}, staticRe.MatchString(atom)
}

// lookup resolves an atom to its catalogue row; an unknown or malformed atom is not found and therefore denied.
func (e *engine) lookup(atom string) (AtomInfo, atomRef, bool) {
	ref, ok := parseAtom(atom)
	if !ok || !e.d.Registry.Has(ref.pattern) {
		return AtomInfo{}, ref, false
	}
	c, ok := e.d.Registry.(Catalog)
	if !ok {
		return AtomInfo{}, ref, false
	}
	info, ok := c.Info(ref.pattern)
	if !ok || len(info.MemberTypes) == 0 || !slices.Contains([]string{"read", "write", "admin"}, info.APIScope) {
		return AtomInfo{}, ref, false
	}
	return info, ref, true
}

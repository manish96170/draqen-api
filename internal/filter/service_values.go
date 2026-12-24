package filter

import (
	"context"
	"errors"
	"strings"
)

// Value resolution (F07 8.2.1 resolveValues): `me`, `team:"mine"` and key/name references become ids before emission, durations become
// absolute dates (see ResolveDate). Nothing here reads a database; lookups go through the Resolver port.
var (
	// ErrMeUnavailable: `me` used without an authenticated viewer (i18n filter.error.me_unavailable). Never resolved to a guess.
	ErrMeUnavailable = errors.New("filter: me is unavailable")
	// ErrUnknownReference: the reference does not exist (code filter.unknown_reference of F07 4.3).
	ErrUnknownReference = errors.New("filter.unknown_reference")
)

// RefStatus is the answer of a Resolver for one reference.
type RefStatus int

const (
	// RefOK: found and readable by the viewer.
	RefOK RefStatus = iota
	// RefHidden: exists but the viewer cannot read it; the value is an empty set, never an error (no existence leak, F07 4.3).
	RefHidden
	// RefUnknown: no such target.
	RefUnknown
)

// Resolver maps one reference text (an issue identifier, a team key, a label name) of the given Field type to an id. It is tenant and
// viewer scoped by the implementation; this package never sees workspace ids.
type Resolver interface {
	ResolveRef(ctx context.Context, fieldType, ref string) (id string, st RefStatus, err error)
}

// Viewer is the caller as value resolution sees it.
type Viewer struct {
	UserID  string
	TeamIDs []string
}

// RefSet is the resolved form of one id-typed value: the ids it stands for. Empty is set when the value resolved to no id (hidden
// target); the comparator then matches nothing, which keeps the value in the plan instead of dropping it.
type RefSet struct {
	IDs   []string
	Empty bool
}

// ResolveID resolves one idv value (F07 4.3): the literal `me` (the viewer), `mine` on a team field (the viewer's teams), a UUID
// (kept as is, no lookup) or a key or name through r. A nil Resolver makes any non-UUID, non-`me` value ErrUnknownReference.
func ResolveID(ctx context.Context, r Resolver, v Viewer, fieldType, raw string) (RefSet, error) {
	switch {
	case raw == "me":
		if v.UserID == "" {
			return RefSet{}, ErrMeUnavailable
		}
		return RefSet{IDs: []string{v.UserID}}, nil
	case raw == "mine" && fieldType == TTeam:
		if len(v.TeamIDs) == 0 {
			return RefSet{Empty: true}, nil
		}
		return RefSet{IDs: append([]string(nil), v.TeamIDs...)}, nil
	case uuidRe.MatchString(raw):
		return RefSet{IDs: []string{strings.ToLower(raw)}}, nil
	case r == nil:
		return RefSet{}, ErrUnknownReference
	}
	id, st, err := r.ResolveRef(ctx, fieldType, raw)
	if err != nil {
		return RefSet{}, err
	}
	switch st {
	case RefOK:
		return RefSet{IDs: []string{id}}, nil
	case RefHidden:
		return RefSet{Empty: true}, nil
	}
	return RefSet{}, ErrUnknownReference
}

// ResolveIDs resolves a list (in/nin) and keeps order and duplicates removed; the first error stops the list (a value that cannot be
// resolved fails the filter, it is never skipped).
func ResolveIDs(ctx context.Context, r Resolver, v Viewer, fieldType string, raws []string) (RefSet, error) {
	var out RefSet
	seen := map[string]bool{}
	for _, raw := range raws {
		s, err := ResolveID(ctx, r, v, fieldType, raw)
		if err != nil {
			return RefSet{}, err
		}
		for _, id := range s.IDs {
			if !seen[id] {
				seen[id] = true
				out.IDs = append(out.IDs, id)
			}
		}
	}
	out.Empty = len(out.IDs) == 0
	return out, nil
}

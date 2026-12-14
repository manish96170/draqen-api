package fieldcfg

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Service is the Resolver. Effective is uncached: the effective cache and its single-flight recompute wrap it in F06-11.
type Service struct {
	Loader Loader
	Status StatusCategories
	Reader ValueReader
	Seeds  DefaultSource
}

var _ Resolver = (*Service)(nil)

// Effective folds every field of the workspace for (team, issue type): code default (built-in registry or custom definition), then the rows of
// that field, then the fixed-field clamps of RULE-44. A row of another team or type, or of an unknown field, is ignored.
func (s *Service) Effective(ctx context.Context, q db.Querier, ws, team uuid.UUID, issueType *uuid.UUID) (*Effective, error) {
	rows, err := s.Loader.Rows(ctx, q, ws, team, issueType)
	if err != nil {
		return nil, err
	}
	defs, err := s.Loader.Defs(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	byField := map[string][]Row{}
	for _, r := range rows {
		if sameID(r.Team, &team) || r.Team == nil {
			if r.IssueType == nil || sameID(r.IssueType, issueType) {
				byField[r.Field] = append(byField[r.Field], r)
			}
		}
	}
	e := &Effective{Defs: defs, TeamID: team, IssueTypeID: issueType, Sources: map[string]SourceMap{}}
	for i := range registry {
		b := registry[i]
		e.add(BuiltinDefault(i), byField, &b)
	}
	for _, d := range defs {
		f := CustomDefault(d.Key, d.Type)
		f.Archived = d.Archived
		e.add(f, byField, nil)
	}
	sortItems(e.Items)
	e.ETag, err = etag(e.Items)
	return e, err
}

func (e *Effective) add(base FieldDefault, byField map[string][]Row, b *Builtin) {
	r, src := Fold(base, byField[base.Field])
	if b != nil {
		r = Clamp(r, *b)
	}
	e.Items = append(e.Items, r)
	e.Sources[r.Field] = src
}

func sameID(a, b *uuid.UUID) bool { return a != nil && b != nil && *a == *b }

var groupRank = map[string]int{"people": 0, "classification": 1, "planning": 2, "effort_dates": 3, "versions_env": 4, "custom": 5, "customer": 6}

func rankOf(r *Resolved) int {
	if r.GroupKey == nil {
		return len(groupRank)
	}
	return groupRank[*r.GroupKey]
}

func sortItems(items []Resolved) {
	slices.SortStableFunc(items, func(a, b Resolved) int {
		if d := rankOf(&a) - rankOf(&b); d != 0 {
			return d
		}
		if c := cmpStrPtr(a.SortKey, b.SortKey); c != 0 {
			return c
		}
		return cmpStr(a.Field, b.Field)
	})
}

func cmpStrPtr(a, b *string) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return cmpStr(*a, *b)
}

func cmpStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func etag(items []Resolved) (string, error) {
	raw, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

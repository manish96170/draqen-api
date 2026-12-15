package fieldcfg

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

// KeyResolver maps a custom field reference (definition id or slug) to the canonical slug. Workspace awareness comes from the definitions it was built from.
type KeyResolver interface {
	ResolveCustomKey(ctx context.Context, ref string) (key string, ok bool)
}

type defKeys struct{ byID, bySlug map[string]string }

func newDefKeys(defs []CustomDef) defKeys {
	d := defKeys{byID: map[string]string{}, bySlug: map[string]string{}}
	for _, x := range defs {
		d.byID[x.ID.String()] = x.Key
		d.bySlug[x.Key] = x.Key
	}
	return d
}

func (d defKeys) ResolveCustomKey(_ context.Context, ref string) (string, bool) {
	if k, ok := d.bySlug[ref]; ok {
		return k, true
	}
	k, ok := d.byID[strings.ToLower(ref)]
	return k, ok
}

// KeyResolver resolves custom ids and slugs from the definitions this fold loaded; it reads nothing else.
func (e *Effective) KeyResolver() KeyResolver { return newDefKeys(e.Defs) }

// resolveChanged canonicalises the Changed set: built-in aliases through NormalizeKeys, custom ids and slugs through kr. A custom reference that
// resolves to nothing (an unknown id) makes the whole set unknown (nil): the update check stays strict (fail closed), never silently dropped.
func resolveChanged(ctx context.Context, kr KeyResolver, raw []string) []string {
	if raw == nil {
		return nil
	}
	out := []string{}
	for _, r := range raw {
		ref, custom := customRef(r)
		if !custom {
			out = append(out, r)
			continue
		}
		k, ok := kr.ResolveCustomKey(ctx, ref)
		if !ok {
			return nil
		}
		out = append(out, CustomRef(k))
	}
	return NormalizeKeys(out)
}

// customRef returns the suffix of a custom key spelling, or a bare uuid.
func customRef(raw string) (string, bool) {
	k := strings.TrimSpace(raw)
	for _, p := range []string{"custom:", "custom.", "custom_fields."} {
		if rest, ok := strings.CutPrefix(k, p); ok {
			return rest, true
		}
	}
	if _, err := uuid.Parse(k); err == nil {
		return k, true
	}
	return "", false
}

// idReader reads a state keyed by slug or, when the slug is absent, by the definition id (persisted custom values are keyed by field id).
type idReader struct {
	inner ValueReader
	ids   map[string]string
}

func (r idReader) Value(state any, field string) (json.RawMessage, bool, error) {
	raw, ok, err := r.inner.Value(state, field)
	if err != nil || ok {
		return raw, ok, err
	}
	if slug, isCustom := strings.CutPrefix(field, "custom:"); isCustom {
		if id, has := r.ids[slug]; has {
			return r.inner.Value(state, "custom:"+id)
		}
	}
	return raw, ok, err
}

func (s *Service) withIDFallback(defs []CustomDef) *Service {
	ids := map[string]string{}
	for _, d := range defs {
		ids[d.Key] = d.ID.String()
	}
	c := *s
	c.Reader = idReader{inner: s.Reader, ids: ids}
	return &c
}

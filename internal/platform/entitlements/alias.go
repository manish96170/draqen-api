package entitlements

import "encoding/json"

// Feature is one feature_registry row (data-model 06 13.2). Kind is boolean, limit, enum or quota; any other kind denies every read.
type Feature struct {
	Key     string
	Kind    string
	Default json.RawMessage
	Aliases []string
}

type index struct {
	feats   map[string]Feature
	aliases map[string]string
}

// buildIndex fails closed on ambiguity: a canonical key always wins over an alias, and an alias claimed by two features (or equal
// to another feature's key) is dropped, so it resolves to nothing and denies.
func buildIndex(fs []Feature) *index {
	ix := &index{feats: make(map[string]Feature, len(fs)), aliases: map[string]string{}}
	for _, f := range fs {
		if _, dup := ix.feats[f.Key]; f.Key == "" || dup {
			continue
		}
		ix.feats[f.Key] = f
	}
	claimed := map[string]string{}
	for _, f := range ix.feats {
		for _, a := range f.Aliases {
			if _, isKey := ix.feats[a]; isKey || a == "" {
				continue
			}
			if prev, seen := claimed[a]; seen && prev != f.Key {
				claimed[a] = ""
				continue
			}
			claimed[a] = f.Key
		}
	}
	for a, k := range claimed {
		if k != "" {
			ix.aliases[a] = k
		}
	}
	return ix
}

// canonical maps a key or an accepted alias (06 24.1) to the canonical key; aliases are never chained.
func (ix *index) canonical(key string) (string, bool) {
	if _, ok := ix.feats[key]; ok {
		return key, true
	}
	k, ok := ix.aliases[key]
	return k, ok
}

// RequiredError is what Check and CheckLimit return when no Renderer is set. apperr imports authz, which imports this package, so
// the frozen "apperr.EntitlementRequired(feature)" cannot be built here: a Renderer adapter (follow-up wiring, see PR) converts it.
// Key, Limit and Used are set by CheckLimit only (extensions {feature,key,limit,used}).
type RequiredError struct {
	Feature, Key string
	Limit, Used  int64
	HasLimit     bool
}

func (e *RequiredError) Error() string { return "entitlements: entitlement required: " + e.Feature }

// Renderer turns a RequiredError into the transport error (apperr.EntitlementRequired with the same extensions).
type Renderer interface {
	Required(e *RequiredError) error
}

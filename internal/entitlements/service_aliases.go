package entitlements

import (
	"encoding/json"
	"sort"

	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

// index maps keys and aliases (06 24.1) to registry rows. Ambiguity fails closed: a canonical key always wins over an alias, and an alias
// claimed by two features is dropped, so it resolves to nothing and denies. Aliases are never chained.
type index struct {
	feats   map[string]pe.Feature
	aliases map[string]string
	order   []string
}

func buildIndex(fs []pe.Feature) *index {
	ix := &index{feats: make(map[string]pe.Feature, len(fs)), aliases: map[string]string{}}
	for _, f := range fs {
		if _, dup := ix.feats[f.Key]; f.Key == "" || dup {
			continue
		}
		ix.feats[f.Key] = f
		ix.order = append(ix.order, f.Key)
	}
	claimed := map[string]string{}
	for _, k := range ix.order {
		for _, a := range ix.feats[k].Aliases {
			if _, isKey := ix.feats[a]; isKey || a == "" {
				continue
			}
			if prev, seen := claimed[a]; seen && prev != k {
				claimed[a] = ""
				continue
			}
			claimed[a] = k
		}
	}
	for a, k := range claimed {
		if k != "" {
			ix.aliases[a] = k
		}
	}
	return ix
}

// canonical returns the registry key of key or of an accepted alias; ok is false for an unknown key.
func (ix *index) canonical(key string) (string, bool) {
	if _, ok := ix.feats[key]; ok {
		return key, true
	}
	k, ok := ix.aliases[key]
	return k, ok
}

func sortedKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

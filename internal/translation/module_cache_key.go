package translation

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// KeyVersion prefixes every cache key; a change of the field layout bumps it so old rows are never read.
const KeyVersion = "v1"

// ErrBadKey is returned for a key input that cannot identify one translation (empty language or provider).
var ErrBadKey = errors.New("translation: cache key input is incomplete")

// KeyInput holds every setting that changes the translated text (F24 8.6, RULE-19). The workspace is not part of the hash (RULE-29): the
// primary key of translation_cache is (workspace_id, key) and every store call is scoped to one workspace.
type KeyInput struct {
	// SourceHash is SourceHash of the block after structural tokens and before glossary tokens.
	SourceHash [32]byte
	SourceLang string
	TargetLang string
	// ProviderKind, ProviderID and Engine name the provider and its model or engine version: a change of any of them misses.
	ProviderKind string
	ProviderID   string
	Engine       string
	// Glossaries maps the ACTIVE glossary ids to their versions.
	Glossaries map[string]int
	Markup     string
	Formality  string
}

// SourceHash is the hash of a protected source block. The source text itself is never stored (RULE-20).
func SourceHash(protected string) [32]byte { return sha256.Sum256([]byte(protected)) }

// CacheKey returns sha256 over the length-prefixed fields of in. Changing any field, or any glossary id or version, changes the key.
func CacheKey(in KeyInput) ([32]byte, error) {
	if in.SourceLang == "" || in.TargetLang == "" || in.ProviderKind == "" {
		return [32]byte{}, ErrBadKey
	}
	if strings.Contains(in.ProviderKind, ":") || strings.Contains(in.ProviderID, ":") {
		return [32]byte{}, ErrBadKey
	}
	h := sha256.New()
	put := func(b []byte) {
		var n [binary.MaxVarintLen64]byte
		h.Write(n[:binary.PutUvarint(n[:], uint64(len(b)))])
		h.Write(b)
	}
	put([]byte(KeyVersion))
	put(in.SourceHash[:])
	for _, s := range []string{in.SourceLang, in.TargetLang, in.ProviderKind + ":" + in.ProviderID, in.Engine} {
		put([]byte(s))
	}
	gl := sortedGlossaries(in.Glossaries)
	put([]byte(fmt.Sprint(len(gl))))
	for _, g := range gl {
		put([]byte(g))
	}
	put([]byte(in.Markup))
	put([]byte(in.Formality))
	var k [32]byte
	copy(k[:], h.Sum(nil))
	return k, nil
}

// sortedGlossaries renders "id:version" sorted, so the key does not depend on map order.
func sortedGlossaries(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for id, v := range m {
		out = append(out, fmt.Sprintf("%s:%d", id, v))
	}
	sort.Strings(out)
	return out
}

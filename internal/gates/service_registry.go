package gates

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Type is one gate type (F06 2.2). Evaluate never writes. Types are built with their ports (see Launch), so the signature carries no Deps.
type Type interface {
	Key() string
	SchemaVersion() int
	// Validate checks cfg against the type's params schema (semantic checks that need the database belong to the publisher).
	Validate(cfg json.RawMessage) error
	// RequiresEntitlement is "" or the entitlement key checked at publish (RULE-19, RULE-27).
	RequiresEntitlement() string
	ApplicableOn() []string
	Evaluate(ctx context.Context, q db.Querier, ch *Change, g Gate) (Result, error)
}

// Registry maps gate type keys to types. It is immutable after NewRegistry, so it is safe for concurrent use. An unknown key is never
// guessed: Get reports false and the evaluator fails the gate closed (RULE-22).
type Registry struct{ types map[string]Type }

func NewRegistry(ts ...Type) (*Registry, error) {
	r := &Registry{types: make(map[string]Type, len(ts))}
	for _, t := range ts {
		if _, dup := r.types[t.Key()]; dup {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateType, t.Key())
		}
		r.types[t.Key()] = t
	}
	return r, nil
}

// Launch is the registry of comment_required, pr_merged (F06 section 1) and required_fields (RULE-17). role_in is the transition ACL (F06 8.3
// round 3 trim; F06-03), so it stays a gate_types orphan.
func Launch(d Deps) *Registry {
	r, err := NewRegistry(commentRequired{d.Comments}, prMerged{d.GitLinks}, requiredFields{d.Values})
	if err != nil {
		panic(err)
	}
	return r
}

func (r *Registry) Get(key string) (Type, bool) {
	t, ok := r.types[key]
	return t, ok
}

func (r *Registry) Keys() []string {
	ks := make([]string, 0, len(r.types))
	for k := range r.types {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// Publish validation codes of RULE-27.
const (
	CodeUnknownType       = "workflow.gate_unknown_type"
	CodeConfigInvalid     = "workflow.gate_config_invalid"
	CodeEntitlementMissed = "workflow.gate_entitlement_missing"
)

// ValidateConfig is the RULE-27 check of one gate at publish: it returns "" when the gate is acceptable, else the validation code.
func (r *Registry) ValidateConfig(key string, cfg json.RawMessage, hasEntitlement func(string) bool) string {
	t, ok := r.Get(key)
	if !ok {
		return CodeUnknownType
	}
	if t.Validate(cfg) != nil {
		return CodeConfigInvalid
	}
	if e := t.RequiresEntitlement(); e != "" && (hasEntitlement == nil || !hasEntitlement(e)) {
		return CodeEntitlementMissed
	}
	return ""
}

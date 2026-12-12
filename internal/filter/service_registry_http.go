package filter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// RegistryResponse is the body of GET /v1/filters/registry (schema FilterRegistry).
type RegistryResponse struct {
	EntityType      Entity            `json:"entity_type"`
	RegistryVersion string            `json:"registry_version"`
	Fields          []Field           `json:"fields"`
	Operators       map[string]OpInfo `json:"operators"`
	Limits          LimitsInfo        `json:"limits"`
	Aliases         map[string]string `json:"aliases"`
	PriorityNames   map[string]int    `json:"priority_names"`
}

// OpInfo describes one comparator: the field types it applies to and its value shape.
type OpInfo struct {
	Types []string `json:"types"`
	Value string   `json:"value"`
}

var operatorInfo = map[string]OpInfo{
	"eq": {[]string{"all"}, "scalar"}, "neq": {[]string{"all"}, "scalar"}, "in": {[]string{"all"}, "list"}, "nin": {[]string{"all"}, "list"},
	"null": {[]string{"all"}, "bool"}, "lt": {[]string{"number", "date", "datetime"}, "scalar"}, "lte": {[]string{"number", "date", "datetime"}, "scalar"},
	"gt": {[]string{"number", "date", "datetime"}, "scalar"}, "gte": {[]string{"number", "date", "datetime"}, "scalar"},
	"eqIgnoreCase": {[]string{"string"}, "scalar"}, "neqIgnoreCase": {[]string{"string"}, "scalar"},
	"startsWith": {[]string{"string"}, "scalar"}, "notStartsWith": {[]string{"string"}, "scalar"},
	"endsWith": {[]string{"string"}, "scalar"}, "notEndsWith": {[]string{"string"}, "scalar"},
	"contains": {[]string{"string", "fts"}, "scalar"}, "notContains": {[]string{"string", "fts"}, "scalar"},
	"containsIgnoreCase": {[]string{"string"}, "scalar"}, "notContainsIgnoreCase": {[]string{"string"}, "scalar"},
	"some": {[]string{"relation"}, "filter"}, "every": {[]string{"relation"}, "filter"}, "none": {[]string{"relation"}, "filter"},
}

// priorityNames is the text sugar of `priority` (F07 4.3); the parser maps it, the client shows it.
var priorityNames = map[string]int{"none": 0, "urgent": 1, "high": 2, "medium": 3, "low": 4}

// Version is the registry_version of an entity: a hash of the full registry, the operators and the limits, so any key change bumps it.
func Version(e Entity) string {
	b, _ := json.Marshal(struct {
		F []Field
		O map[string]OpInfo
		L LimitsInfo
	}{Registry(e), operatorInfo, Limits()})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// BuildRegistry returns the registry of e pruned for the viewer: a customer or guest sees only the customer_filterable fields, and a
// field that needs an atom the viewer lacks is left out. ok is false for an unknown entity.
func BuildRegistry(ctx Ctx, e Entity, defs []CustomFieldInfo) (RegistryResponse, bool) {
	if !e.Valid() {
		return RegistryResponse{}, false
	}
	var fs []Field
	aliases := map[string]string{}
	for _, f := range append(Registry(e), customEntries(ctx, e, defs)...) {
		if ctx.restricted() && !f.CustomerFilterable || f.RequiresAtom != nil && !ctx.holds(*f.RequiresAtom) {
			continue
		}
		fs = append(fs, f)
		for _, a := range f.Aliases {
			aliases[a] = f.Key
		}
	}
	return RegistryResponse{EntityType: e, RegistryVersion: Version(e), Fields: fs, Operators: usedOperators(fs), Limits: Limits(),
		Aliases: aliases, PriorityNames: priorityNames}, true
}

func usedOperators(fs []Field) map[string]OpInfo {
	out := map[string]OpInfo{}
	for _, f := range fs {
		for _, op := range f.Ops {
			out[op] = operatorInfo[op]
		}
	}
	return out
}

// customEntries turns viewable definitions into `custom_fields.<key>` registry entries. Archived definitions, unknown types and every
// definition for a customer or guest are left out.
func customEntries(ctx Ctx, e Entity, defs []CustomFieldInfo) []Field {
	if !SupportsCustom(e) || ctx.restricted() {
		return nil
	}
	var out []Field
	for _, d := range defs {
		if d.Archived {
			continue
		}
		f, ok := customField(CustomPrefix+d.Key, d.Type)
		if !ok {
			continue
		}
		f.Values = append([]string(nil), d.Options...)
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// ETag is the strong validator of a pruned registry: the version plus a hash of the served fields (custom ones included), so two
// viewers with different registries never share a validator.
func ETag(r RegistryResponse) string {
	b, _ := json.Marshal(r.Fields)
	sum := sha256.Sum256(b)
	return `"` + r.RegistryVersion + "-" + hex.EncodeToString(sum[:4]) + `"`
}

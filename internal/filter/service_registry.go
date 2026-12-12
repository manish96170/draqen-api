package filter

import "strings"

// Operator sets per field class (F07 4.2, 04 9.7 comparator set).
var (
	opsID    = []string{"eq", "neq", "in", "nin", "null"}
	opsNum   = []string{"eq", "neq", "in", "nin", "null", "lt", "lte", "gt", "gte"}
	opsBool  = []string{"eq", "neq", "null"}
	opsFTS   = []string{"contains", "notContains"}
	opsQuant = []string{"some", "every", "none"}
	opsStr   = []string{"eq", "neq", "in", "nin", "null", "eqIgnoreCase", "neqIgnoreCase", "startsWith", "notStartsWith", "endsWith",
		"notEndsWith", "contains", "notContains", "containsIgnoreCase", "notContainsIgnoreCase"}
)

func mk(key, typ, card string, ops []string) Field {
	return Field{Key: key, Type: typ, Cardinality: card, Ops: ops, Aliases: []string{}, Local: true, Label: "filter.field." + key}
}

func sid(key string) Field              { return mk(key, TID, "one", opsID) }
func str(key string) Field              { return mk(key, TString, "one", opsStr) }
func num(key string) Field              { return mk(key, TNumber, "one", opsNum) }
func dat(key string) Field              { return mk(key, TDate, "one", opsNum) }
func dtm(key string) Field              { return mk(key, TDatetime, "one", opsNum) }
func bl(key string) Field               { return mk(key, TBool, "one", opsBool) }
func fts(key string) Field              { return mk(key, TFTS, "one", opsFTS).remote() }
func enm(key string, v ...string) Field { f := mk(key, TEnum, "one", opsID); f.Values = v; return f }

// one and many build a relation: id comparators (eq and in on a to-many field mean "contains"), and the nested filter of the related
// entity named by nested; many adds some, every and none.
func one(key, typ, nested string) Field {
	f := mk(key, typ, "one", opsID)
	f.Nested = nested
	return f
}

func many(key, typ, nested string) Field {
	f := mk(key, typ, "many", append(append([]string{}, opsID...), opsQuant...))
	f.Nested = nested
	return f
}

func (f Field) al(a ...string) Field { f.Aliases = a; return f }
func (f Field) cust() Field          { f.CustomerFilterable = true; return f }
func (f Field) remote() Field        { f.Local = false; return f }
func (f Field) ci() Field            { f.CIOnly = true; return f }
func (f Field) atom(a string) Field  { f.RequiresAtom = &a; return f }

func (f Field) rng(lo, hi float64) Field {
	f.Min, f.Max, f.Integer = &lo, &hi, true
	return f
}

// Registry returns a copy of the fields of an entity in registry order (04 9.7 keys plus search); nil for an unknown entity.
func Registry(e Entity) []Field {
	switch e {
	case EntityIssue:
		return append(append([]Field{}, issueScalars...), issueRelations...)
	case EntityProject:
		return append([]Field{}, projectFields...)
	case EntityCustomer:
		return append([]Field{}, customerFields...)
	}
	return nil
}

// Lookup finds a field of an entity by exact key; aliases are parser sugar and do not match.
func Lookup(e Entity, key string) (Field, bool) { return find(Registry(e), key) }

func find(fs []Field, key string) (Field, bool) {
	for _, f := range fs {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

// NestedFields returns the fields a nested filter on a related entity may use: the sub registry of a relation, or the registry of the
// entity itself for issue, project and customer.
func NestedFields(name string) ([]Field, bool) {
	if e := Entity(name); e.Valid() {
		return Registry(e), true
	}
	fs, ok := nestedRegistries[name]
	return fs, ok
}

// CustomPrefix is the key prefix of custom fields (issue and project only).
const CustomPrefix = "custom_fields."

// SupportsCustom reports whether the entity has `custom_fields.<key>` keys (04 9.7: none on customers in v1).
func SupportsCustom(e Entity) bool { return e == EntityIssue || e == EntityProject }

func customKey(key string) (string, bool) { return strings.CutPrefix(key, CustomPrefix) }

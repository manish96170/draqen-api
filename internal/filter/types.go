package filter

// Entity is the filtered entity type of a registry (04 9.7 per-entity keys).
type Entity string

// The entities that have a registry.
const (
	EntityIssue    Entity = "issue"
	EntityProject  Entity = "project"
	EntityCustomer Entity = "customer"
)

// Valid reports whether e has a registry.
func (e Entity) Valid() bool { return e == EntityIssue || e == EntityProject || e == EntityCustomer }

// AST is a decoded filter-ast.v1 document. Validate and Normalize never mutate their input.
type AST = map[string]any

// Normalized is a validated document in normal form with its filter_hash (F07 4.7).
type Normalized struct {
	AST  AST
	Hash string
}

// Problem is one finding of Validate; Path is the dotted location below `filter`, Code one of the filter.* codes of errors.go.
type Problem struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Ctx is what Validate needs from the request. It is pure data and a function: this package has no database access.
// MemberType is internal, customer or guest; any other value is treated like a guest (fail closed). Has answers whether the viewer
// holds an atom (customer.financial.read, security.level.read). Custom may be nil.
type Ctx struct {
	MemberType string
	Has        func(atom string) bool
	Custom     CustomFields
}

func (c Ctx) restricted() bool { return c.MemberType != "internal" }

func (c Ctx) holds(atom string) bool { return c.Has != nil && c.Has(atom) }

// Field is one registry entry (F07 4.6). Nested names the sub registry of a relation (a nested filter on the related entity),
// Values the closed value set of an enum, Min and Max the bounds of a number.
type Field struct {
	Key                string   `json:"key"`
	Type               string   `json:"type"`
	Cardinality        string   `json:"cardinality"`
	Aliases            []string `json:"aliases"`
	Ops                []string `json:"ops"`
	Nested             string   `json:"nested,omitempty"`
	Values             []string `json:"values,omitempty"`
	Min                *float64 `json:"min,omitempty"`
	Max                *float64 `json:"max,omitempty"`
	CustomerFilterable bool     `json:"customer_filterable"`
	RequiresAtom       *string  `json:"requires_atom"`
	Local              bool     `json:"local"`
	CIOnly             bool     `json:"ci_only,omitempty"`
	Integer            bool     `json:"integer,omitempty"`
	Custom             bool     `json:"-"`
	Label              string   `json:"label_i18n"`
}

// Field types (F07 4.6).
const (
	TID, TString, TNumber, TDate, TDatetime, TBool, TEnum = "id", "string", "number", "date", "datetime", "bool", "enum"
	TUser, TTeam, TLabel, TStatus, TProject, TCycle       = "user", "team", "label", "status", "project", "cycle"
	TMilestone, TComponent, TIssueType, TCustomer         = "milestone", "component", "issue_type", "customer"
	TVersion, TSecurityLevel, TCustom, TFTS               = "version", "security_level", "custom", "fts"
)

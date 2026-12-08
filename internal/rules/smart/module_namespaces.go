package smart

// roots are the whitelisted namespaces of F18 8.5. Anything else is `rules.unknown_namespace`.
var roots = map[string]bool{
	"issue": true, "trigger": true, "actor": true, "rule": true, "workspace": true,
	"now": true, "vars": true, "step": true, "param": true,
}

// IsRoot reports whether name is a whitelisted namespace.
func IsRoot(name string) bool { return roots[name] }

// Ref is one path referenced by a template (used by the validator for `rule_references` and the taint check).
type Ref struct {
	Path []Seg
	Pos  int
}

// Refs lists every path the template references, in source order.
func (t *Template) Refs() []Ref {
	var out []Ref
	for _, p := range t.Parts {
		if p.Expr != nil {
			out = append(out, Ref{Path: p.Expr.Path, Pos: p.Expr.Pos})
		}
	}
	return out
}

// CheckNamespaces returns one error per reference whose root is not whitelisted. `param` is only valid in templates
// (allowParam), where it is replaced at instantiate.
func (t *Template) CheckNamespaces(allowParam bool) []*Error {
	var out []*Error
	for _, r := range t.Refs() {
		root := r.Path[0].Name
		if !IsRoot(root) || root == "param" && !allowParam {
			out = append(out, &Error{Code: CodeUnknownNS, Pos: r.Pos, Path: PathString(r.Path), Detail: "namespace " + root + " is not allowed"})
		}
	}
	return out
}

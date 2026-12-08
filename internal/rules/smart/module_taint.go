package smart

// Taints is the static leaf registry the publish check reads (F18-04 provides the real one): the taint of a
// referenced path, and false when the path is not a known leaf.
type Taints interface {
	Taint(path []Seg) (Taint, bool)
}

// CheckTaint is the publish-time check (F18 8.5): every referenced leaf must be a known leaf, and when the sink
// audience is external every leaf must be customer_safe. All findings are returned, in source order.
func (t *Template) CheckTaint(tx Taints, external bool) []*Error {
	var out []*Error
	for _, r := range t.Refs() {
		path := PathString(r.Path)
		taint, ok := tx.Taint(r.Path)
		switch {
		case !ok:
			out = append(out, &Error{Code: CodeUnknownField, Pos: r.Pos, Path: path, Detail: "unknown leaf"})
		case external && taint != CustomerSafe:
			out = append(out, &Error{Code: CodeInternalToExternal, Pos: r.Pos, Path: path, Detail: "internal value in an external sink"})
		}
	}
	return out
}

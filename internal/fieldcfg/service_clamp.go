package fieldcfg

import "slices"

// Clamp applies the registry flags to a folded built-in field (RULE-44): fixed fields cannot be hidden or lowered below always; fields flagged
// req:no cannot be required; fields flagged hide:no stay visible; fields flagged cust:no ignore customer attributes. The publish validation
// rejects such rows; the clamp is the read-side guarantee (fail safe) and is part of the golden vectors.
func Clamp(r Resolved, b Builtin) Resolved {
	if (b.Fixed || !b.Hide) && !r.IsVisible {
		r.IsVisible = true
	}
	if b.Fixed && r.RequiredMode != RequiredAlways {
		r.RequiredMode = RequiredAlways
		r.RequiredStatusIDs, r.RequiredStatusCategories = nil, nil
	}
	if !b.Req && !b.Fixed && r.RequiredMode != RequiredNever {
		r.RequiredMode = RequiredNever
		r.RequiredStatusIDs, r.RequiredStatusCategories = nil, nil
	}
	if !b.Cust {
		r.CustomerVisible, r.CustomerEditable = false, CustomerNever
	}
	if r.RequiredStatusIDs == nil {
		r.RequiredStatusIDs = nonNilSlice(slices.Clone(r.RequiredStatusIDs))
	}
	if r.RequiredStatusCategories == nil {
		r.RequiredStatusCategories = []string{}
	}
	return r
}

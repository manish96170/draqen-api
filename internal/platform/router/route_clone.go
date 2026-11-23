package router

func (r *Route) clone() *Route {
	if r == nil {
		return nil
	}
	c := *r
	c.Permissions = append([]string(nil), r.Permissions...)
	if r.Cost.Includes != nil {
		c.Cost.Includes = make(map[string]int, len(r.Cost.Includes))
		for k, v := range r.Cost.Includes {
			c.Cost.Includes[k] = v
		}
	}
	return &c
}

func cloneRoutes(rs []Route) []Route {
	out := make([]Route, len(rs))
	for i := range rs {
		out[i] = *rs[i].clone()
	}
	return out
}

package router

import (
	"net/url"
	"regexp"
	"strconv"
)

const (
	defaultFirst = 50
	maxFirst     = 250
	maxAfterLen  = 512
)

var orderByRe = regexp.MustCompile(`^-?[a-z][a-z0-9_]{0,63}$`)

// Page reads first (default 50, 1..250), after (at most 512 characters), order_by (a lowercase identifier, optional leading -; the list
// handler whitelists the column) and count=true|false. last and before are rejected: pagination is forward only. A repeated parameter is
// rejected. First is always set.
func (r *Request) Page() (Pagination, error) {
	q := r.Query
	if q == nil && r.Request != nil {
		q = r.URL.Query()
	}
	p := Pagination{}
	first := defaultFirst
	for _, k := range []string{"last", "before"} {
		if _, ok := q[k]; ok {
			return p, invalid(k, "backward_paging", "Backward paging is not supported; use first and after.")
		}
	}
	one := func(k string) (string, bool, error) {
		v, ok := q[k]
		if len(v) > 1 {
			return "", ok, invalid(k, "repeated", "The parameter may appear once.")
		}
		if !ok {
			return "", false, nil
		}
		return v[0], true, nil
	}
	if v, ok, err := one("first"); err != nil {
		return p, err
	} else if ok {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > maxFirst {
			return p, invalid("first", "out_of_range", "first must be an integer from 1 to 250.")
		}
		first = n
	}
	p.First = &first
	return p.rest(q, one)
}

func (p Pagination) rest(q url.Values, one func(string) (string, bool, error)) (Pagination, error) {
	var err error
	if p.After, _, err = one("after"); err != nil || len(p.After) > maxAfterLen {
		return p, orPageErr(err, "after", "after is too long.")
	}
	if p.OrderBy, _, err = one("order_by"); err != nil || (p.OrderBy != "" && !orderByRe.MatchString(p.OrderBy)) {
		return p, orPageErr(err, "order_by", "order_by is not a valid column name.")
	}
	c, ok, err := one("count")
	if err != nil || ok && c != "true" && c != "false" {
		return p, orPageErr(err, "count", "count must be true or false.")
	}
	p.Count = c == "true"
	return p, nil
}

func orPageErr(err error, path, msg string) error {
	if err != nil {
		return err
	}
	return invalid(path, "invalid", msg)
}

// PageInfo is the forward-only page_info of 12-api-conventions section 4.
type PageInfo struct {
	HasNextPage bool    `json:"has_next_page"`
	EndCursor   *string `json:"end_cursor"`
}

// Connection is the list envelope: nodes (never null) and page_info; total_count only when asked for.
type Connection[T any] struct {
	Nodes      []T      `json:"nodes"`
	PageInfo   PageInfo `json:"page_info"`
	TotalCount *int     `json:"total_count,omitempty"`
}

// PageOf slices rows (fetched with first+1) to first and builds page_info; cursorOf encodes the position of the last returned row.
func PageOf[T any](rows []T, first int, cursorOf func(last T) (string, error)) (Connection[T], error) {
	c := Connection[T]{Nodes: []T{}}
	if first < 1 {
		first = defaultFirst
	}
	if len(rows) > first {
		c.PageInfo.HasNextPage, rows = true, rows[:first]
	}
	c.Nodes = append(c.Nodes, rows...)
	if len(rows) > 0 {
		s, err := cursorOf(rows[len(rows)-1])
		if err != nil {
			return c, err
		}
		c.PageInfo.EndCursor = &s
	}
	return c, nil
}

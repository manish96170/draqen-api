package releases

import (
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

func queryUUID(r *router.Request, name string) (*uuid.UUID, error) {
	s := r.Query.Get(name)
	if s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, apperr.Validation(apperr.FieldError{Path: name, Code: "invalid_uuid", Message: "Not a valid id."})
	}
	return &id, nil
}

func listQuery(r *router.Request) (ListQuery, error) {
	pg, err := r.Page()
	if err != nil {
		return ListQuery{}, err
	}
	var in ListQuery
	if in.TeamID, err = queryUUID(r, "team_id"); err != nil {
		return in, err
	}
	if in.ProjectID, err = queryUUID(r, "project_id"); err != nil {
		return in, err
	}
	if s := r.Query.Get("state"); s != "" {
		for _, p := range strings.Split(s, ",") {
			if st := State(p); st.Valid() {
				in.States = append(in.States, st)
			} else {
				return in, apperr.Validation(apperr.FieldError{Path: "state", Code: "invalid", Message: "Unknown state."})
			}
		}
	}
	in.Q, in.IncludeArchived, in.First, in.After = r.Query.Get("q"), r.Query.Get("include_archived") == "true", askedFirst(r, pg), pg.After
	if len(in.Q) > 100 {
		return in, apperr.Validation(apperr.FieldError{Path: "q", Code: "too_long", Message: "q is at most 100 characters."})
	}
	return in, nil
}

// PageDTO is the PlanningVersionPage of the contract.
type PageDTO struct {
	Nodes    []DTO           `json:"nodes"`
	PageInfo router.PageInfo `json:"page_info"`
}

func pageDTO(pg Page[Version]) PageDTO {
	out := PageDTO{Nodes: make([]DTO, 0, len(pg.Nodes))}
	for _, v := range pg.Nodes {
		out.Nodes = append(out.Nodes, ToDTO(v))
	}
	out.PageInfo.HasNextPage = pg.HasNext
	if pg.EndCursor != "" {
		c := pg.EndCursor
		out.PageInfo.EndCursor = &c
	}
	return out
}

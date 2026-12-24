package releases

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type issueDTO struct {
	ID          uuid.UUID   `json:"id"`
	Identifier  string      `json:"identifier"`
	Title       string      `json:"title"`
	StatusID    uuid.UUID   `json:"status_id"`
	StatusCat   string      `json:"status_category"`
	IssueTypeID uuid.UUID   `json:"issue_type_id"`
	AssigneeIDs []uuid.UUID `json:"assignee_ids"`
	Priority    int         `json:"priority"`
}

type issuesPage struct {
	Nodes    []issueDTO      `json:"nodes"`
	PageInfo router.PageInfo `json:"page_info"`
}

func issuesQuery(r *router.Request, id uuid.UUID) (IssuesQuery, error) {
	pg, err := r.Page()
	if err != nil {
		return IssuesQuery{}, err
	}
	in := IssuesQuery{VersionID: id, Kind: Kind(r.Query.Get("kind")), First: askedFirst(r, pg), After: pg.After}
	switch in.Kind {
	case "":
		in.Kind = KindFix
	case KindFix, KindAffects:
	default:
		return in, apperr.Validation(apperr.FieldError{Path: "kind", Code: "invalid", Message: "kind is fix or affects."})
	}
	switch r.Query.Get("unresolved") {
	case "":
	case "true", "false":
		u := r.Query.Get("unresolved") == "true"
		in.Unresolved = &u
	default:
		return in, apperr.Validation(apperr.FieldError{Path: "unresolved", Code: "invalid", Message: "unresolved is true or false."})
	}
	if r.Query.Get("filter") != "" {
		return in, apperr.Validation(apperr.FieldError{Path: "filter", Code: "releases.not_supported", Message: "The filter AST is not available on this endpoint yet."})
	}
	return in, nil
}

func toIssuesPage(pg Page[IssueRow]) issuesPage {
	out := issuesPage{Nodes: make([]issueDTO, 0, len(pg.Nodes))}
	for _, x := range pg.Nodes {
		a := x.AssigneeIDs
		if a == nil {
			a = []uuid.UUID{}
		}
		out.Nodes = append(out.Nodes, issueDTO{x.ID, x.Identifier, x.Title, x.StatusID, x.StatusCategory, x.IssueTypeID, a, x.Priority})
	}
	out.PageInfo.HasNextPage = pg.HasNext
	if pg.EndCursor != "" {
		c := pg.EndCursor
		out.PageInfo.EndCursor = &c
	}
	return out
}

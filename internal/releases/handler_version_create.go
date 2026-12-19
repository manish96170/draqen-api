package releases

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type createBody struct {
	ScopeType   ScopeType  `json:"scope_type"`
	TeamID      *uuid.UUID `json:"team_id"`
	ProjectID   *uuid.UUID `json:"project_id"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	StartDate   *string    `json:"start_date"`
	ReleaseDate *string    `json:"release_date"`
}

// CreateVersion is POST /v1/versions (createVersion): a planned version in the workspace, a team or a project. Needs version.manage on that
// scope. 409 version_name_taken for a name in use in the scope (case-insensitive, RULE-22).
func CreateVersion(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		var b createBody
		if err := r.Bind(&b); err != nil {
			return nil, err
		}
		in := CreateInput(b)
		if fe := ValidateScope(in.ScopeType, in.TeamID, in.ProjectID); fe != nil {
			return nil, mapErr(fe)
		}
		sc := authz.Scope{}
		if in.TeamID != nil {
			sc.TeamID = *in.TeamID
		}
		if in.ProjectID != nil {
			sc.ProjectID = *in.ProjectID
		}
		err := d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			return d.Gate.Require(ctx, r.Actor, atomVersionManage, sc, true)
		})
		if err != nil {
			return nil, err
		}
		var res Result
		var sync func() int64
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			sync = syncReader(tx)
			res, err = d.Svc.Create(ctx, tx, in)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return result(http.StatusCreated, res, sync()), nil
	}
}

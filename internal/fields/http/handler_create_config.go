package fieldshttp

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// GetCreateConfig is GET /v1/teams/{id}/create-config?type= (getCreateConfig): the fields of the create form for the caller. Needs
// field.config.read on the team; a team the caller cannot see is 404, a type not enabled in the team is 422 not_enabled_in_team (RULE-53).
func GetCreateConfig(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		team, err := pathID(r)
		if err != nil {
			return nil, err
		}
		ref := r.Query.Get("type")
		if len(ref) > 64 {
			return nil, apperr.Validation(apperr.FieldError{Path: "type", Code: "invalid", Message: "Too long."})
		}
		var typ *uuid.UUID
		var c caller
		ws := r.Actor.WorkspaceID
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			if typ, err = d.Types.Resolve(ctx, tx, ws, team, ref); err != nil {
				return mapErr(err)
			}
			if err = d.Gate.Require(ctx, r.Actor, "field.config.read", authz.Scope{TeamID: team}, true); err != nil {
				return err
			}
			c, err = d.Prepare(ctx, tx, r.Actor, team)
			return err
		})
		if err != nil {
			return nil, err
		}
		cfg, err := d.finish(ctx, r.Actor, c, team, typ, nil)
		if err != nil {
			return nil, err
		}
		return respond(r, cfg), nil
	}
}

package workflowhttp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
)

type gateTypeOut struct {
	Key                 string          `json:"key"`
	SchemaVersion       int             `json:"schema_version"`
	ParamsSchema        json.RawMessage `json:"params_schema"`
	RequiresEntitlement *string         `json:"requires_entitlement"`
	ApplicableOn        []string        `json:"applicable_on"`
	Available           bool            `json:"available"`
}

// ListGateTypes is GET /v1/gate-types (listGateTypes): the gate types the editor offers with their parameter schemas. Needs gate.read; the
// entitlement gates is the router's.
func ListGateTypes(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		var rows []lifecycle.GateType
		err := d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			if err := d.Gate.Require(ctx, r.Actor, "gate.read", authz.Scope{}, false); err != nil {
				return err
			}
			var err error
			rows, err = d.Lifecycle.GateTypes(ctx, tx, r.Actor)
			return err
		})
		if err != nil {
			return nil, err
		}
		nodes := make([]gateTypeOut, 0, len(rows))
		for _, g := range rows {
			nodes = append(nodes, gateTypeOut{g.Key, g.SchemaVersion, g.ParamsSchema, g.RequiresEntitlement, g.ApplicableOn, g.Available})
		}
		return &router.Response{Status: http.StatusOK, Body: map[string]any{"nodes": nodes}}, nil
	}
}

package fieldshttp

//authz:public the service asks config.version.read after its reads

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ListFieldConfigVersions is GET /v1/field-configs/versions: published versions, newest first, in sealed keyset pages (503 without a cursor key).
func ListFieldConfigVersions(d MatrixDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		pg, err := r.Page()
		if err != nil {
			return nil, err
		}
		var nodes []map[string]any
		var info map[string]any
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			p, err := d.Svc.Versions(ctx, tx, r.Actor, d.Cursors, *pg.First, pg.After)
			if err != nil {
				return err
			}
			for _, v := range p.Nodes {
				nodes = append(nodes, map[string]any{"number": v.Number, "source": v.Source, "comment": v.Comment, "published_by": v.PublishedBy, "published_at": v.PublishedAt})
			}
			info = map[string]any{"has_next_page": p.HasNext, "end_cursor": p.EndCursor}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if nodes == nil {
			nodes = []map[string]any{}
		}
		return okBody(map[string]any{"nodes": nodes, "page_info": info}), nil
	}
}

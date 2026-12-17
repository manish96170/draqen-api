package cycles

//authz:public the service authorizes cycle.read on the team after its reads (service_core.go); one audit-writing denial point keeps the lock order

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ListCycles is GET /v1/cycles (listCycles): keyset pages by (starts_at, id) of one team, filtered by state. Needs cycle.read on the team; a private
// team the caller is not in answers 404. The service reads and checks the atom; the handler asks again after the read (lock order: domain reads before
// the audit row of a denial). Without a cursor key the page cannot be signed and the answer is 503 (fail closed, OPEN lane A).
func ListCycles(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		in, picker, err := listQuery(r)
		if err != nil {
			return nil, err
		}
		var pg Page[Cycle]
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			pg, err = d.Svc.List(ctx, tx, in)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: http.StatusOK, Body: pageDTO(pg, picker)}, nil
	}
}

package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

type frag func(b *sqlb.Builder) string

func (f frag) Write(b *sqlb.Builder) string { return f(b) }

// Get reads one customer by uuid or slug through the composed predicate; a row the actor cannot see (another workspace, a customer-scoped grant, a
// deleted row) is NotFound, exactly as a missing one. A merged-away row is returned (RULE-8: old links redirect).
func (PgStore) Get(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ref string) (Customer, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: AtomRead, Entity: "customer", Alias: "c", Mode: visibility.Get})
	if err != nil {
		return Customer{}, err
	}
	if comp.DenyAll() {
		return Customer{}, forbidden()
	}
	byID := "c.slug = "
	var arg any = ref
	if id, perr := uuid.Parse(ref); perr == nil {
		byID, arg = "c.id = ", id
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return "SELECT " + cols + " FROM customers c WHERE " + comp.Predicate().Write(b) + " AND " + byID + b.Arg(arg)
	}), 1)
	c, err := scanRow(q.QueryRow(ctx, stmt, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, NotFound()
	}
	return c, err
}

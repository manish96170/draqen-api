package customers

import (
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

func dirOf(desc bool) string {
	if desc {
		return "DESC"
	}
	return "ASC"
}

// orderBy is the ORDER BY of one sort. Every order is the forward or the backward scan of one ix_customers_* index (the three nullable sorts have an
// index for each direction, so nulls sort last both ways, RULE-56); the id direction comes with the order.
func orderBy(o Order) string {
	s := o.Expr + " " + dirOf(o.Desc)
	if o.Nullable {
		s += " NULLS LAST"
	}
	return s + ", c.id " + dirOf(o.IDDesc)
}

// after is the keyset condition for the rows after the cursor in the order of orderBy: past the key in its direction, or on the key with a later id,
// or (nullable key) in the null block, which is last. A key that cannot be null also gets the plain bound, which the planner uses as an index bound.
func after(b *sqlb.Builder, o Order, c Cursor) string {
	idOp, keyOp, bound := ">", ">", ">="
	if o.IDDesc {
		idOp = "<"
	}
	if o.Desc {
		keyOp, bound = "<", "<="
	}
	id := b.Arg(c.ID) + "::uuid"
	if c.Null {
		return "(" + o.Expr + " IS NULL AND c.id " + idOp + " " + id + ")"
	}
	v := b.Arg(c.Val) + "::" + o.Cast
	cond := "(" + o.Expr + " " + keyOp + " " + v + " OR (" + o.Expr + " = " + v + " AND c.id " + idOp + " " + id + ")"
	if o.Nullable {
		return cond + " OR " + o.Expr + " IS NULL)"
	}
	return cond + ") AND " + o.Expr + " " + bound + " " + v
}

func scanListRow(rows pgx.Rows) (Customer, Cursor, error) {
	var sort *string
	var c Customer
	ptrs, finish := scanTargets(&c)
	err := rows.Scan(append(ptrs, &sort)...)
	finish()
	cur := Cursor{ID: c.ID, Null: sort == nil}
	if sort != nil {
		cur.Val = *sort
	}
	return c, cur, err
}

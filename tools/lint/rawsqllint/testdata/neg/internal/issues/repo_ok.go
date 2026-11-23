package issues

import "fmt"

const q = "outbox events are written by the platform"

func ok(ctx context.Context, db Querier, b *sqlb.Builder, id string) {
	sql, args := b.Build()
	db.Query(ctx, sql, args...)
	db.Exec(ctx, sqlcDeleteIssue, id)
	db.QueryRow(ctx, frag.SQL(), id)
	_ = fmt.Sprintf("select an option %s", id)
	_ = "update the record"
	fmt.Sprintf("x")
}

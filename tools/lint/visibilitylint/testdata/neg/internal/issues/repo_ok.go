package issues

func List(ctx context.Context, q Querier, c visibility.Composer) {
	v, _ := c.Compose(ctx, q, visibility.Request{})
	q.Query(ctx, "SELECT id FROM issues i WHERE "+v.Where)
}

func Exempt(ctx context.Context, q Querier) {
	q.Query(ctx, "SELECT id FROM issues -- visibility:exempt system job reads all rows")
}

func Write(ctx context.Context, q Querier) {
	q.Exec(ctx, "DELETE FROM issues WHERE id = $1")
	q.Exec(ctx, "UPDATE issues SET title = $1")
}

func Other(ctx context.Context, q Querier) {
	q.Query(ctx, "SELECT id FROM teams")
	q.Query(ctx, "SELECT id FROM issues_archive")
}

package issues

func List(ctx context.Context, q Querier) {
	q.Query(ctx, "SELECT id FROM issues i WHERE i.workspace_id = $1")
}

func Links(ctx context.Context, q Querier) {
	q.Query(ctx, `SELECT l.id FROM public.Issue_Links l`)
}

func Count(ctx context.Context, q Querier) {
	q.Query(ctx, "SELECT count(*) FROM tasks t JOIN comments c ON c.task_id = t.id")
}

func WrongPlace(ctx context.Context, q Querier, c visibility.Composer) {
	other()
}

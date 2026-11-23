package outbox

func f(ctx context.Context, q Querier) {
	q.Exec(ctx, queries.RelayOutbox, 1)
}

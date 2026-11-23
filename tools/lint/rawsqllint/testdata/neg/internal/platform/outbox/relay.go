package outbox

func f(ctx context.Context, q Querier) {
	q.Exec(ctx, "UPDATE outbox SET relayed_at = now() WHERE id = $1")
}

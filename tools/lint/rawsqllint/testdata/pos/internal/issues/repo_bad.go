package issues

import "fmt"

func bad(ctx context.Context, q Querier, id string) {
	q.QueryRow(ctx, "SELECT id FROM issues WHERE id = $1", id)
	q.Exec(ctx, "DELETE FROM issues WHERE id = "+id)
	q.Query(ctx, fmt.Sprintf("SELECT id FROM issues WHERE id = %s", id))
	q.Exec(ctx, "SET LOCAL app.workspace_id = 'x'")
	_ = "SELECT set_config('app.role', 'x', true)"
	_ = "INSERT INTO outbox (id) VALUES ($1)"
	_ = "select * from consumer_inbox"
}

package db

var _ = "SELECT set_config('app.workspace_id', $1, true)"
var _ = "SET LOCAL statement_timeout = 5000"

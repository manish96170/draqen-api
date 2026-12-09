package runtimecfg

import "testing"

const (
	appRef = "file:///etc/draqen/secrets/db_app_dsn"
	sqsQ   = "queue: { provider: sqs, url_prefix: \"https://q.example.com/p\" }"
)

func TestInvalidValues(t *testing.T) {
	runInvalid(t, []invalidCase{
		{"bad enum", rep("mode: pg", "mode: mongo"), []string{CodeBadValue + "@db.mode"}},
		{"bound zero", rep("max: 10", "max: 0"), []string{CodeBadValue + "@db.pool.max"}},
		{"missing profile", rep("profile: vm\n", ""), []string{CodeRequired + "@profile"}},
		{"inline value in ref", rep(appRef, "postgres"+"://u:p@h/db"), []string{CodeInlineSecret + "@db.app_dsn_ref"}},
		{"credentials in url", rep("https://app.example.com", "https://u:p@app.example.com"), []string{CodeInlineSecret + "@public_base_url"}},
		{"env ref to owner dsn", rep(appRef, "env://DB_MIGRATE_DSN"), []string{CodeOwnerDSN + "@db.app_dsn_ref"}},
		{"env ref to libpq", rep(appRef, "env://PGPASSWORD"), []string{CodeOwnerDSN + "@db.app_dsn_ref"}},
		{"relative file ref", rep(appRef, "file://rel/x"), []string{CodeBadRef + "@db.app_dsn_ref"}},
		{"dotdot file ref", rep(appRef, "file:///a/../b"), []string{CodeBadRef + "@db.app_dsn_ref"}},
		{"ref scheme mismatch", rep(appRef, "env://X"), []string{CodeRefScheme + "@db.app_dsn_ref"}},
		{"matrix queue", rep("queue: { provider: postgres }", sqsQ), []string{CodeMatrix + "@queue.provider"}},
		{"sqs without prefix", rep("queue: { provider: postgres }", "queue: { provider: sqs }"), []string{CodeRequired + "@queue.url_prefix"}},
		{"localfs replicas", rep("stage: prod", "stage: prod\nreplicas: 3"), []string{CodeMatrix + "@replicas"}},
		{"localfs lock", rep("witness", "lock"), []string{CodeMatrix + "@objects.audit_anchor_mode"}},
		{"ws outside aws", rep("push: inproc-sse", "push: ws"), []string{CodeMatrix + "@realtime.push"}},
		{"bad cidr", rep("127.0.0.1/32", "nope"), []string{CodeBadValue + "@edge.trusted_proxies[0]"}},
		{"several at once", func(s string) string {
			return rep("mode: pg", "mode: x")(rep("source: systemd", "source: eventbridge")(s)) + "\nz: 1\n"
		},
			[]string{CodeBadValue + "@db.mode", CodeMatrix + "@scheduler.source", CodeUnknownKey + "@z"}},
	})
}

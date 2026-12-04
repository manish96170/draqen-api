//go:build dbtest

package db_test

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

// PgBouncer 1.22.1 in transaction pooling mode with ONE server connection, so every client shares it (the shape of the Neon pooler).
// Provenance: the PgBouncer project publishes no container image. edoburu/pgbouncer is built from github.com/edoburu/docker-pgbouncer
// (a thin entrypoint over the distribution package). The multi-platform index is pinned by digest, reviewed 2026-11-24 (inspect it with
// `docker buildx imagetools inspect edoburu/pgbouncer:1.22.1-p0`); update the tag and digest together, and rerun this suite.
// Owner decision pending: build PgBouncer from the upstream tarball in CI instead of trusting a third-party publisher.
const bouncerImage = "edoburu/pgbouncer:1.22.1-p0@sha256:7f39cf2f872c8d9a0bb0e6a5440c3bf5814036eccf284102870ab08e2603a2c7"

// unavailable fails when DRAQEN_TEST_REQUIRE_DOCKER=1 and otherwise skips loudly (stderr), so a skipped suite is never read as a pass.
func unavailable(t *testing.T, format string, args ...any) {
	t.Helper()
	msg := fmt.Sprintf(format, args...)
	if os.Getenv("DRAQEN_TEST_REQUIRE_DOCKER") == "1" {
		t.Fatalf("pgbouncer suite cannot run and DRAQEN_TEST_REQUIRE_DOCKER=1: %s", msg)
	}
	fmt.Fprintf(os.Stderr, "!!! SKIPPED, NOT PASSED: %s: %s (set DRAQEN_TEST_REQUIRE_DOCKER=1 to make this a failure)\n", t.Name(), msg)
	t.Skipf("SKIPPED, NOT PASSED: %s", msg)
}

// startBouncer fronts the database of appDSN (a testkit clone, draqen_app) and returns the bouncer DSN. max_prepared_statements is 1000
// as on Neon; the running configuration is asserted, not assumed.
func startBouncer(t *testing.T, appDSN string) string {
	t.Helper()
	u, err := url.Parse(appDSN)
	if err != nil {
		t.Fatal("invalid app DSN (value withheld)")
	}
	pw, _ := u.User.Password()
	prefix, suffix, token := bouncerPrefix(), nameSuffix(), mustHex(16)
	name, network := prefix+"-"+suffix, prefix+"-net-"+suffix
	sweepStale(prefix)
	pgOut, err := dockerBG("ps", "--filter", "publish="+u.Port(), "--format", "{{.Names}}")
	pgNames := strings.Fields(pgOut)
	if err != nil || len(pgNames) != 1 {
		unavailable(t, "cannot find the postgres container to bridge")
	}
	pgName := pgNames[0]
	// Each guard is registered before its resource is created and removes it only if it carries this run's token, so an ambiguous create,
	// a failure, a panic or an interrupt cleans up, and an existing object with the same name is never touched. LIFO: container, then network.
	var netMaybe, ctrMaybe atomic.Bool
	netMaybe.Store(true)
	guard(t, func() error { return removeSettled("network", network, token, &netMaybe) })
	if out, err := docker(dockerCtx, bouncerRunTimeout, append(append([]string{"network", "create"}, ownLabels(token)...), network)...); err != nil {
		unavailable(t, "cannot create the bridge network (%s)", out[:min(len(out), 200)])
	}
	netMaybe.Store(false)
	if out, err := dockerBG("network", "connect", network, pgName); err != nil {
		unavailable(t, "cannot connect postgres to the bridge network (%s)", out[:min(len(out), 200)])
	}
	ctrMaybe.Store(true)
	guard(t, func() error { return removeSettled("container", name, token, &ctrMaybe) })
	args := append([]string{"run", "-d", "--rm", "--name", name, "--network", network, "-p", "127.0.0.1::5432"}, ownLabels(token)...)
	args = append(args, "-e", "DB_HOST="+pgName, "-e", "DB_PORT=5432", "-e", "DB_USER="+u.User.Username(), "-e", "DB_PASSWORD="+pw,
		"-e", "POOL_MODE=transaction", "-e", "DEFAULT_POOL_SIZE=1", "-e", "MAX_CLIENT_CONN=50", "-e", "AUTH_TYPE=scram-sha-256",
		"-e", "MAX_PREPARED_STATEMENTS=1000", bouncerImage)
	if out, err := docker(dockerCtx, bouncerRunTimeout, args...); err != nil {
		unavailable(t, "cannot start pgbouncer container (%s)", out[:min(len(out), 200)])
	}
	ctrMaybe.Store(false)
	if afterBouncerStart != nil {
		afterBouncerStart(t)
	}
	out, err := dockerBG("port", name, "5432/tcp")
	if err != nil {
		unavailable(t, "no pgbouncer port mapping")
	}
	_, port, _ := net.SplitHostPort(strings.Split(out, "\n")[0])
	bu := *u
	bu.Host = "127.0.0.1:" + port
	waitBouncer(t, bu.String())
	cfg, err := dockerBG("exec", name, "cat", "/etc/pgbouncer/pgbouncer.ini")
	if err != nil || !strings.Contains(cfg, "max_prepared_statements = 1000") || !strings.Contains(cfg, "pool_mode = transaction") {
		t.Fatal("running pgbouncer configuration is not transaction mode with max_prepared_statements = 1000")
	}
	return bu.String()
}

func waitBouncer(t *testing.T, dsn string) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		c, err := pgx.Connect(context.Background(), dsn)
		if err == nil {
			var one int
			err = c.QueryRow(context.Background(), "SELECT 1").Scan(&one)
			_ = c.Close(context.Background())
			if err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			unavailable(t, "pgbouncer cannot reach postgres")
		}
	}
}

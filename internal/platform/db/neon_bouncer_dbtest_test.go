//go:build dbtest

package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// pgbouncer 1.22 in transaction pooling mode with ONE server connection, so every client shares it (the shape of the Neon pooler).
const bouncerImage = "edoburu/pgbouncer:1.22.1-p0"

func startBouncer(t *testing.T, pgDSN string) string {
	t.Helper()
	u, err := url.Parse(pgDSN)
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "dq-u55-" + hex.EncodeToString(b)
	args := []string{"run", "-d", "--rm", "--name", name, "--add-host=host.docker.internal:host-gateway", "-p", "127.0.0.1::5432",
		"-e", "DB_HOST=host.docker.internal", "-e", "DB_PORT=" + u.Port(), "-e", "DB_USER=" + u.User.Username(), "-e", "DB_PASSWORD=" + pw,
		"-e", "POOL_MODE=transaction", "-e", "DEFAULT_POOL_SIZE=1", "-e", "MAX_CLIENT_CONN=50", "-e", "AUTH_TYPE=scram-sha-256", bouncerImage}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Skipf("cannot start pgbouncer container (%s): skipped, not passed", strings.TrimSpace(string(out[:min(len(out), 200)])))
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Skip("no pgbouncer port mapping")
	}
	addr := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	_, port, _ := net.SplitHostPort(addr)
	bu := *u
	bu.Host = "127.0.0.1:" + port
	bu.Path = "/postgres"
	deadline := time.Now().Add(30 * time.Second)
	for {
		c, err := pgx.Connect(context.Background(), bu.String())
		if err == nil {
			var one int
			err = c.QueryRow(context.Background(), "SELECT 1").Scan(&one)
			_ = c.Close(context.Background())
			if err == nil {
				return bu.String()
			}
		}
		if time.Now().After(deadline) {
			t.Skipf("pgbouncer cannot reach postgres (sqlstate %q): skipped, not passed", sqlState(err))
		}
		time.Sleep(300 * time.Millisecond)
	}
}

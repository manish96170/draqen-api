package testkit

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

const (
	pgImage     = dockerargs.Image
	labelKey    = dockerargs.LabelKey
	labelPID    = dockerargs.LabelPID
	labelHost   = dockerargs.LabelHost
	templateDB  = "draqen_tpl"
	roleMigrate = "draqen_migrate"
	roleApp     = "draqen_app"
)

// errNoDocker means the tests cannot run here; callers skip (or fail when DRAQEN_TEST_REQUIRE_DOCKER=1).
var errNoDocker = errors.New("testkit: docker is not available")

// bootstrapRolesSQL is the TEST-ONLY container bootstrap (see sql/bootstrap_roles.sql); the DEC-1 roles come from deploy/sql/draqen_roles.sql.
//
//go:embed sql/bootstrap_roles.sql
var bootstrapRolesSQL string

// cluster is one throwaway PostgreSQL container per test process. The superuser password is used for the bootstrap only.
type cluster struct {
	name, addr           string
	rootPW, migPW, appPW string
	cloneMu              sync.Mutex
}

var (
	sharedMu  sync.Mutex
	shared    *cluster
	sharedErr error
	sharedUp  bool
)

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *cluster) dsn(user, pw, db string) string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(user, pw), Host: c.addr, Path: "/" + db, RawQuery: "sslmode=disable"}
	return u.String()
}

func (c *cluster) migrateDSN(db string) string { return c.dsn(roleMigrate, c.migPW, db) }
func (c *cluster) appDSN(db string) string     { return c.dsn(roleApp, c.appPW, db) }

func getCluster(ctx context.Context) (*cluster, error) {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if !sharedUp {
		sharedUp = true
		shared, sharedErr = startCluster(ctx)
		if sharedErr == nil {
			sharedErr = buildTemplate(ctx, shared)
		}
		if sharedErr != nil && shared != nil {
			removeContainer(shared.name)
			shared = nil
		}
	}
	return shared, sharedErr
}

// StopCluster removes the container of this process (Main calls it; a watcher and the reaper cover a killed process).
func StopCluster() {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if shared != nil {
		removeContainer(shared.name)
		shared = nil
	}
	sharedUp = false
}

func removeContainer(name string) { _ = exec.Command("docker", "rm", "-fv", name).Run() } //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data

func startCluster(ctx context.Context) (*cluster, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, errNoDocker
	}
	if err := exec.CommandContext(ctx, "docker", "info").Run(); err != nil {
		return nil, errNoDocker
	}
	reapStale()
	c := &cluster{name: "dq-testkit-" + randHex(6), rootPW: randHex(16), migPW: randHex(16), appPW: randHex(16)}
	args := dockerargs.PGRun(c.name, c.rootPW,
		"-c", "fsync=off", "-c", "synchronous_commit=off", "-c", "full_page_writes=off", "-c", "max_connections=300")
	if out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput(); err != nil { //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
		return nil, fmt.Errorf("testkit: cannot start %s: %s", pgImage, firstLine(out))
	}
	watch(c.name)
	out, err := exec.CommandContext(ctx, "docker", "port", c.name, "5432/tcp").Output() //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
	if err != nil {
		return c, errors.New("testkit: container has no port mapping")
	}
	c.addr = strings.TrimSpace(strings.Split(string(out), "\n")[0])
	return c, c.bootstrap(ctx)
}

func (c *cluster) bootstrap(ctx context.Context) error {
	var last error
	for deadline := clock.System().Now().Add(60 * time.Second); clock.System().Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
		conn, err := pgx.Connect(ctx, c.dsn("postgres", c.rootPW, "postgres"))
		if err != nil {
			last = err
			continue
		}
		defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
		rolesSQL, err := readRolesScript()
		if err != nil {
			return err
		}
		script := strings.NewReplacer("{{mig_pw}}", c.migPW, "{{app_pw}}", c.appPW, "{{roles_sql}}", rolesSQL).Replace(bootstrapRolesSQL)
		for i, q := range strings.Split(script, "\n;;\n") {
			if _, err = conn.Exec(ctx, q, pgx.QueryExecModeSimpleProtocol); err != nil {
				return fmt.Errorf("testkit: role bootstrap step %d failed (%s)", i, sqlState(err))
			}
		}
		return nil
	}
	return fmt.Errorf("testkit: postgres not ready: %w", last)
}

//go:build dbtest

package security

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

const none = "<no-context>"

// env is what the suite runs through: the pool under test and the declared owner step (fixture DDL only; never used to create rows).
type env struct {
	pool      *pgxpool.Pool
	owner     func(sql string) error
	checkRole bool
}

var boxes struct {
	sync.Mutex
	names []string
}

func TestMain(m *testing.M) {
	os.Setenv("DRAQEN_TEST_REQUIRE_DOCKER", "1") // a skipped database run is a vacuous pass: it must fail
	code := m.Run()
	boxes.Lock()
	for _, n := range boxes.names {
		_ = exec.Command("docker", "rm", "-fv", n).Run()
	}
	boxes.Unlock()
	testkit.StopCluster()
	os.Exit(code)
}

// suiteUser is the member every suite transaction acts for (F00-U65: user_cursors rows are private to the context user).
const suiteUser = "00000000-0000-0000-0000-0000000000c9"

// inTx runs fn in one transaction under workspace ws (none: no GUC at all); it commits when commit is set, else rolls back.
func inTx(pool *pgxpool.Pool, ws string, commit bool, fn func(ctx context.Context, tx pgx.Tx) error) error {
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if ws != none {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true), set_config('app.user_id', $2, true), set_config('app.member_type', 'internal', true)`, ws, suiteUser); err != nil {
			return err
		}
	}
	if err := fn(ctx, tx); err != nil {
		return err
	}
	if commit {
		return tx.Commit(ctx)
	}
	return nil
}

func state(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	if err != nil {
		return "no-sqlstate"
	}
	return ""
}

var stateRe = regexp.MustCompile(`\(([0-9A-Z]{5})\)`)

// recTB turns the Fatalf of testkit.OwnerExec into an error, so a test can run an owner step that is expected to fail.
type recTB struct {
	testing.TB
	msg  string
	done chan struct{}
}

func (r *recTB) Helper() {}
func (r *recTB) Fatalf(f string, a ...any) {
	r.msg = fmt.Sprintf(f, a...)
	close(r.done)
	runtime.Goexit()
}

func ownerOf(t testing.TB, d *testkit.TestDB) func(string) error {
	return func(sql string) error {
		r := &recTB{TB: t, done: make(chan struct{})}
		go func() {
			defer func() {
				select {
				case <-r.done:
				default:
					close(r.done)
				}
			}()
			d.OwnerExec(r, sql)
		}()
		<-r.done
		if r.msg == "" {
			return nil
		}
		if m := stateRe.FindStringSubmatch(r.msg); m != nil {
			return &pgconn.PgError{Code: m[1], Message: r.msg}
		}
		return errors.New(r.msg)
	}
}

func newEnv(t testing.TB, o testkit.Options) (*testkit.TestDB, env) {
	t.Helper()
	d := testkit.NewDBWith(t, o)
	return d, env{pool: d.Pool(), owner: ownerOf(t, d), checkRole: true}
}

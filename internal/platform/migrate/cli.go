package migrate

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// CLI backs `dq migrate up|down|status|repair|new|partitions|rehome` (F00 section 11; wired into cmd/dq by F28-U19).
type CLI struct {
	Getenv func(string) string                                          // nil means os.Getenv
	Out    io.Writer                                                    // nil means discard
	Clock  clock.Clock                                                  // nil means the system clock; used by `new`
	Open   func(ctx context.Context, dsn string) (store, func(), error) // nil dials PostgreSQL with Dial
	Verify func(ctx context.Context, c *pgx.Conn) error                 // the role check of the bootstrap (db.AssertRoles); wired by cmd/dq
}

const usage = "usage: migrate up [-contract] [-bootstrap | -bootstrap-plan] [-roles-script F] | partitions | rehome <table> | down -yes [-n N] | status | repair | new <module> <name> [-phase expand|contract]  (flags: -dir, -release; DSN from DB_MIGRATE_DSN; -bootstrap reads DB_BOOTSTRAP_DSN and DRAQEN_ROLE_SECRET_REFS)"

// ErrUsage is matched (errors.Is) by a wrong command, an unknown subcommand or a bad flag; the message is unchanged.
var ErrUsage = errors.New("migrate usage")

type usageError struct{ msg string }

func (e usageError) Error() string        { return e.msg }
func (e usageError) Is(target error) bool { return target == ErrUsage }

func (c CLI) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return usageError{usage}
	}
	switch args[0] {
	case "up", "down", "status", "repair", "new", "partitions", "rehome":
	default:
		return usageError{usage} // before any connection is made
	}
	getenv, out := c.Getenv, c.Out
	if getenv == nil {
		getenv = os.Getenv
	}
	if out == nil {
		out = io.Discard
	}
	fl := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	dir := fl.String("dir", "db/migrations", "migrations root")
	rel := fl.String("release", ReleaseFromEnv(getenv), "app release recorded with applied files")
	contract := fl.Bool("contract", false, "also run contract files behind their gate")
	yes := fl.Bool("yes", false, "confirm a down")
	n := fl.Int("n", 1, "steps for down")
	phase := fl.String("phase", "expand", "phase for new")
	rf := rolesFlags{}
	rf.register(fl)
	if err := fl.Parse(reorder(args[1:])); err != nil {
		return usageError{fmt.Sprintf("migrate: %v\n%s", err, usage)}
	}
	want := operands(args[0])
	if n := fl.NArg(); n != want {
		return usageError{fmt.Sprintf("migrate: %s takes %d operand(s), got %d (%q)\n%s", args[0], want, n, fl.Args(), usage)} // before any connection
	}
	if args[0] == "new" {
		return c.scaffold(*dir, *phase, fl.Args(), out)
	}
	if args[0] == "down" && !*yes {
		return errors.New("migrate: down needs -yes (dev and staging only; production is forward-only)")
	}
	if (rf.run || rf.plan || rf.script != "") && args[0] != "up" {
		return usageError{"migrate: the bootstrap flags belong to `up`\n" + usage}
	}
	ra := runArgs{dir: *dir, release: *rel, contract: *contract, n: *n, table: fl.Arg(0)}
	if rf.run || rf.plan {
		rp, err := c.rolesParams(getenv, rf)
		if err != nil || rf.plan {
			return planOrErr(rp, err, out)
		}
		ra.roles = rp
	}
	dsn := getenv("DB_MIGRATE_DSN")
	if dsn == "" {
		return ErrNoDSN
	}
	ra.autoDrop = getenv(partitions.EnvAutoDrop)
	return c.execute(ctx, args[0], dsn, ra, out)
}

type runArgs struct {
	dir, release string
	contract     bool
	n            int
	table        string
	roles        *RolesParams
	autoDrop     string // DRAQEN_PARTITION_AUTODROP
}

func (c CLI) execute(ctx context.Context, cmd, dsn string, a runArgs, out io.Writer) error {
	if cmd == "rehome" {
		return c.rehome(ctx, dsn, a.table, out)
	}
	if cmd == "partitions" {
		res, err := Partitions(ctx, PartitionParams{DSN: dsn, Clock: c.Clock, AutoDrop: a.autoDrop, open: c.Open})
		printPartitions(out, res)
		return err
	}
	if cmd == "up" {
		recs, err := Up(ctx, UpParams{DSN: dsn, Dir: a.dir, Release: a.release, Contract: a.contract, Clock: c.Clock, Roles: a.roles, open: c.Open})
		printRecords(out, "up", recs)
		return err
	}
	open := c.Open
	if open == nil {
		open = openPg
	}
	st, closeFn, err := open(ctx, dsn)
	if err != nil {
		return err
	}
	defer closeFn()
	r, err := New(st, os.DirFS(a.dir), Options{Release: a.release, Contract: a.contract})
	if err != nil {
		return err
	}
	return c.dispatch(ctx, r, cmd, a.n, out)
}

func (c CLI) dispatch(ctx context.Context, r *Runner, cmd string, n int, out io.Writer) error {
	var recs []Record
	var err error
	switch cmd {
	case "down":
		recs, err = r.Down(ctx, n)
	case "repair":
		recs, err = r.Repair(ctx)
	case "status":
		rows, err := r.Status(ctx)
		for _, s := range rows {
			_, _ = fmt.Fprintf(out, "%-8s %s %d %s (%s)\n", s.State, s.Module, s.Version, s.Name, s.Phase)
		}
		return err
	default:
		return errors.New(usage)
	}
	printRecords(out, cmd, recs)
	return err
}

func openPg(ctx context.Context, dsn string) (store, func(), error) {
	conn, err := Dial(ctx, dsn, 15*time.Minute, 30*time.Second)
	if err != nil {
		return nil, nil, err
	}
	return NewPgStore(conn, nil), func() { _ = conn.Close(context.WithoutCancel(ctx)) }, nil
}

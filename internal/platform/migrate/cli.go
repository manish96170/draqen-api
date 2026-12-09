package migrate

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// CLI backs `dq migrate up|down|status|repair|new|partitions` (F00 section 11; wired into cmd/dq by F28-U19).
type CLI struct {
	Getenv func(string) string                                          // nil means os.Getenv
	Out    io.Writer                                                    // nil means discard
	Clock  clock.Clock                                                  // nil means the system clock; used by `new`
	Open   func(ctx context.Context, dsn string) (store, func(), error) // nil dials PostgreSQL with Dial
}

const usage = "usage: migrate up [-contract] | partitions | down -yes [-n N] | status | repair | new <module> <name> [-phase expand|contract]  (flags: -dir, -release; DSN from DB_MIGRATE_DSN)"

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
	case "up", "down", "status", "repair", "new", "partitions":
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
	if err := fl.Parse(reorder(args[1:])); err != nil {
		return usageError{fmt.Sprintf("migrate: %v\n%s", err, usage)}
	}
	want := 0
	if args[0] == "new" {
		want = 2 // <module> <name>
	}
	if n := fl.NArg(); n != want {
		return usageError{fmt.Sprintf("migrate: %s takes %d operand(s), got %d (%q)\n%s", args[0], want, n, fl.Args(), usage)} // before any connection
	}
	if args[0] == "new" {
		return c.scaffold(*dir, *phase, fl.Args(), out)
	}
	if args[0] == "down" && !*yes {
		return errors.New("migrate: down needs -yes (dev and staging only; production is forward-only)")
	}
	dsn := getenv("DB_MIGRATE_DSN")
	if dsn == "" {
		return ErrNoDSN
	}
	return c.execute(ctx, args[0], dsn, runArgs{*dir, *rel, *contract, *n}, out)
}

type runArgs struct {
	dir, release string
	contract     bool
	n            int
}

func (c CLI) execute(ctx context.Context, cmd, dsn string, a runArgs, out io.Writer) error {
	if cmd == "partitions" {
		res, err := Partitions(ctx, PartitionParams{DSN: dsn, Clock: c.Clock, open: c.Open})
		for _, n := range res.Created {
			_, _ = fmt.Fprintf(out, "partitions created %s\n", n)
		}
		_, _ = fmt.Fprintf(out, "partitions existing %d\n", res.Existing)
		return err
	}
	if cmd == "up" {
		recs, err := Up(ctx, UpParams{DSN: dsn, Dir: a.dir, Release: a.release, Contract: a.contract, Clock: c.Clock, open: c.Open})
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

func printRecords(out io.Writer, cmd string, recs []Record) {
	for _, rec := range recs {
		_, _ = fmt.Fprintf(out, "%s %s %d %s\n", cmd, rec.Module, rec.Version, rec.Name)
	}
}

// reorder moves flags after positional arguments to the front so `new issues add_x -phase expand` works.
func reorder(a []string) []string {
	var flags, pos []string
	for i := 0; i < len(a); i++ {
		switch {
		case strings.HasPrefix(a[i], "-") && (a[i] == "-phase" || a[i] == "-dir" || a[i] == "-release" || a[i] == "-n") && i+1 < len(a):
			flags, i = append(flags, a[i], a[i+1]), i+1
		case strings.HasPrefix(a[i], "-"):
			flags = append(flags, a[i])
		default:
			pos = append(pos, a[i])
		}
	}
	return append(flags, pos...)
}

func openPg(ctx context.Context, dsn string) (store, func(), error) {
	conn, err := Dial(ctx, dsn, 15*time.Minute, 30*time.Second)
	if err != nil {
		return nil, nil, err
	}
	return NewPgStore(conn, nil), func() { _ = conn.Close(context.WithoutCancel(ctx)) }, nil
}

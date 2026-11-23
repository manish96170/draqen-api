package testkit

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// reapStale removes containers of dead test processes (or older than reapAfter) left behind by a killed run.
func reapStale() {
	out, err := exec.Command("docker", "ps", "-aq", "--filter", "label="+labelKey+"=1", "--format",
		`{{.ID}} {{.Label "`+labelPID+`"}} {{.Label "`+labelStart+`"}}`).Output()
	if err != nil {
		return
	}
	for _, ln := range strings.Split(string(out), "\n") {
		f := strings.Fields(ln)
		if len(f) != 3 {
			continue
		}
		pid, _ := strconv.Atoi(f[1])
		started, _ := strconv.ParseInt(f[2], 10, 64)
		if !processAlive(pid) || clock.System().Now().Sub(time.Unix(started, 0)) > reapAfter {
			removeContainer(f[0])
		}
	}
}

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return "no sqlstate"
}

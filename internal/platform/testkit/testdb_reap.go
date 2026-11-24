package testkit

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

func hostID() string { return dockerargs.HostID() }

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// reapStale removes containers whose owner process is verifiably dead on this host. A live owner is never reaped, however old.
func reapStale() {
	out, err := exec.Command("docker", "ps", "-a", "--no-trunc", "--filter", "label="+labelKey+"=1", "--format",
		`{{.ID}} {{.Label "`+labelPID+`"}} {{.Label "`+labelHost+`"}}`).Output()
	if err != nil {
		return
	}
	for _, ln := range strings.Split(string(out), "\n") {
		f := strings.Fields(ln)
		if len(f) != 3 || f[2] != hostID() {
			continue // another host (shared or remote daemon): its owner cannot be verified here
		}
		if pid, err := strconv.Atoi(f[1]); err == nil && !processAlive(pid) {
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

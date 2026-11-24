package testkit

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

func hostID() string { return dockerargs.HostID() }

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// startSlack tolerates clock rounding between a process start time (1 s resolution) and a container creation time.
const startSlack = 3 * time.Second

// ownerAlive reports whether the process that owns a container is still that process: a live pid that started after the container was
// created is a reused pid (the owner died). When the start time cannot be read the owner counts as alive, so a live run is never killed.
func ownerAlive(pid int, created time.Time) bool {
	if !processAlive(pid) {
		return false
	}
	if start, ok := processStart(pid); ok && start.After(created.Add(startSlack)) {
		return false
	}
	return true
}

func processStart(pid int) (time.Time, bool) {
	cmd := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid))
	cmd.Env = append(cmd.Environ(), "LC_ALL=C", "TZ=UTC")
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("Mon Jan _2 15:04:05 2006", strings.Join(strings.Fields(string(out)), " "), time.UTC)
	return t, err == nil
}

func containerCreated(id string) (time.Time, bool) {
	out, err := exec.Command("docker", "inspect", "-f", "{{.Created}}", id).Output()
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(out)))
	return t, err == nil
}

// removeWithVolumes removes one container by its full id together with its anonymous volumes. Only the volumes this container mounts are
// touched (never a prune), and a volume still in use by another container makes `docker volume rm` fail harmlessly.
func removeWithVolumes(id string) {
	out, _ := exec.Command("docker", "inspect", "-f", `{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}} {{end}}{{end}}`, id).Output()
	_ = exec.Command("docker", "rm", "-fv", id).Run()
	for _, v := range strings.Fields(string(out)) {
		if len(v) == 64 {
			_ = exec.Command("docker", "volume", "rm", v).Run()
		}
	}
}

// reapStale removes containers that carry the testkit label and whose owner process is verifiably dead on this host (including a reused
// pid). A live owner is never reaped, however old; unlabelled containers are never touched.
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
		pid, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		created, ok := containerCreated(f[0])
		if !ok {
			created = clock.System().Now()
		}
		if !ownerAlive(pid, created) {
			removeWithVolumes(f[0])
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

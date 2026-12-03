package testkit

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

func hostID() string { return dockerargs.HostID() }

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// startSlack tolerates 1 s rounding between two `ps` readings of the same process.
const startSlack = 2

// reapTimeout bounds every docker and ps subprocess of the reaper so a hung daemon cannot stall test startup.
var reapTimeout = 20 * time.Second

func reapOut(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), reapTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...) //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// ownerAlive reports whether the process that owns a container is still that process. The start time recorded in the container label
// and the current one both come from this host's `ps`, so no daemon clock is involved; a live pid whose start differs is a reused pid.
// When either start time is unknown the owner counts as alive, so a live run is never killed.
func ownerAlive(pid int, startLabel string) bool {
	if !processAlive(pid) {
		return false
	}
	want, err := strconv.ParseInt(startLabel, 10, 64)
	if err != nil {
		return true
	}
	if got, ok := dockerargs.ProcStart(pid); ok && (got-want > startSlack || want-got > startSlack) {
		return false
	}
	return true
}

// removeWithVolumes removes one testkit container by its full id together with its own anonymous volumes. A volume is removed only when
// it is mounted by this container, the container carries the testkit label, and Docker marks the volume anonymous
// (com.docker.volume.anonymous); a named volume is never removed, whatever its name looks like. No prune.
func removeWithVolumes(id string) {
	out, err := reapOut("inspect", "-f", `{{index .Config.Labels "`+labelKey+`"}} {{range .Mounts}}{{if eq .Type "volume"}}{{.Name}} {{end}}{{end}}`, id)
	f := strings.Fields(string(out))
	_, _ = reapOut("rm", "-fv", id)
	if err != nil || len(f) < 2 || f[0] != "1" {
		return
	}
	for _, v := range f[1:] {
		if anonymousVolume(v) {
			_, _ = reapOut("volume", "rm", v)
		}
	}
}

func anonymousVolume(name string) bool {
	out, err := reapOut("volume", "inspect", "-f", "{{json .Labels}}", name)
	if err != nil {
		return false
	}
	var labels map[string]string
	if json.Unmarshal(out, &labels) != nil {
		return false
	}
	_, ok := labels["com.docker.volume.anonymous"]
	return ok
}

// reapStale removes containers that carry the testkit label and whose owner process is verifiably dead on this host (including a reused
// pid). A live owner is never reaped, however old; unlabelled containers are never touched.
func reapStale() {
	out, err := reapOut("ps", "-a", "--no-trunc", "--filter", "label="+labelKey+"=1", "--format",
		`{{.ID}} {{.Label "`+labelPID+`"}} {{.Label "`+labelHost+`"}} {{.Label "`+dockerargs.LabelStart+`"}}`)
	if err != nil {
		return
	}
	for _, ln := range strings.Split(string(out), "\n") {
		f := strings.Fields(ln)
		if len(f) < 3 || f[2] != hostID() {
			continue // another host (shared or remote daemon): its owner cannot be verified here
		}
		pid, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		start := ""
		if len(f) > 3 {
			start = f[3]
		}
		if !ownerAlive(pid, start) {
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

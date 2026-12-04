// Package dockerargs builds the one standard `docker run` argument list for throwaway Postgres test containers. The postgres image
// declares VOLUME, so a container without --tmpfs on the data dir leaves an anonymous volume behind; every helper must use PGRun.
// It has no dependencies so any test package can import it without an import cycle.
package dockerargs

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	Image      = "postgres:16-alpine"
	LabelKey   = "draqen-testkit"
	LabelPID   = "draqen-testkit-pid"
	LabelHost  = "draqen-testkit-host"
	LabelStart = "draqen-testkit-start"
	DataDir    = "/var/lib/postgresql/data"
)

// HostID identifies this host so the reaper never touches containers of another daemon user.
func HostID() string {
	h, _ := os.Hostname()
	return strings.ReplaceAll(h, " ", "_")
}

// ProcStart returns the start time of process pid as unix seconds, read from the local `ps`. It is compared only with another reading of
// the same process on the same host, never with a daemon timestamp, so clock skew between client and daemon cannot matter.
func ProcStart(pid int) (int64, bool) {
	cmd := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid)) //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
	cmd.Env = append(cmd.Environ(), "LC_ALL=C", "TZ=UTC")
	out, err := cmd.Output()
	if err != nil {
		return 0, false
	}
	t, err := time.ParseInLocation("Mon Jan _2 15:04:05 2006", strings.Join(strings.Fields(string(out)), " "), time.UTC)
	return t.Unix(), err == nil
}

// PGRun returns the arguments after `docker` for a detached, auto-removed Postgres with a tmpfs data dir, the reaper labels and a
// random host port. extra are appended after the image (postgres server flags).
func PGRun(name, password string, extra ...string) []string {
	args := []string{"run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::5432",
		"--label", LabelKey + "=1", "--label", LabelPID + "=" + strconv.Itoa(os.Getpid()), "--label", LabelHost + "=" + HostID()}
	if st, ok := ProcStart(os.Getpid()); ok {
		args = append(args, "--label", LabelStart+"="+strconv.FormatInt(st, 10))
	}
	args = append(args, "--tmpfs", DataDir, "-e", "POSTGRES_PASSWORD="+password, Image)
	return append(args, extra...)
}

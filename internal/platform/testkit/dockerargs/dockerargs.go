// Package dockerargs builds the one standard `docker run` argument list for throwaway Postgres test containers. The postgres image
// declares VOLUME, so a container without --tmpfs on the data dir leaves an anonymous volume behind; every helper must use PGRun.
// It has no dependencies so any test package can import it without an import cycle.
package dockerargs

import (
	"os"
	"strconv"
	"strings"
)

const (
	Image     = "postgres:16-alpine"
	LabelKey  = "draqen-testkit"
	LabelPID  = "draqen-testkit-pid"
	LabelHost = "draqen-testkit-host"
	DataDir   = "/var/lib/postgresql/data"
)

// HostID identifies this host so the reaper never touches containers of another daemon user.
func HostID() string {
	h, _ := os.Hostname()
	return strings.ReplaceAll(h, " ", "_")
}

// PGRun returns the arguments after `docker` for a detached, auto-removed Postgres with a tmpfs data dir, the reaper labels and a
// random host port. extra are appended after the image (postgres server flags).
func PGRun(name, password string, extra ...string) []string {
	args := []string{"run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::5432",
		"--label", LabelKey + "=1", "--label", LabelPID + "=" + strconv.Itoa(os.Getpid()), "--label", LabelHost + "=" + HostID(),
		"--tmpfs", DataDir, "-e", "POSTGRES_PASSWORD=" + password, Image}
	return append(args, extra...)
}

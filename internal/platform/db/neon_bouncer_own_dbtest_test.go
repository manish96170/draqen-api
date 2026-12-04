//go:build dbtest

package db_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

const runLabel = "draqen-bouncer-run"

var (
	cleanupTimeout          = 20 * time.Second
	bouncerRunTimeout       = 90 * time.Second
	dockerCtx, cancelDocker = context.WithCancel(context.Background())
	inflight                sync.WaitGroup
)

// docker runs one command bounded by timeout. Creation commands pass parent = dockerCtx so a signal cancels them; the signal path waits
// (inflight) for them to end before it removes anything, so a removal cannot overtake a creation.
func docker(parent context.Context, timeout time.Duration, args ...string) (string, error) {
	inflight.Add(1)
	defer inflight.Done()
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// waitDocker blocks, bounded, until every in-flight docker command has ended (after cancelDocker).
func waitDocker() {
	done := make(chan struct{})
	go func() { inflight.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}

// removeSettled is removeOwned, repeated for a few seconds while a creation may still be in flight at the daemon (the CLI was cancelled or
// timed out after submitting it), so a late create is also caught. A creation that is known to have finished needs one pass.
func removeSettled(kind, name, token string, maybeInFlight *atomic.Bool) error {
	passes := 1
	if maybeInFlight.Load() {
		passes = 6
	}
	var err error
	for i := 0; i < passes; i++ {
		if err = removeOwned(kind, name, token); err != nil {
			return err
		}
		if i+1 < passes {
			time.Sleep(500 * time.Millisecond)
		}
	}
	return err
}

func dockerBG(args ...string) (string, error) {
	return docker(context.Background(), cleanupTimeout, args...)
}

func absent(out string) bool {
	o := strings.ToLower(out)
	return strings.Contains(o, "no such") || strings.Contains(o, "not found")
}

// removeOwned removes the container or network name only if its run label equals token. An existing object of someone else, or one that is
// already gone, is left alone. A network is emptied of attached endpoints first.
func removeOwned(kind, name, token string) error {
	insp, rm := []string{"inspect", "-f", `{{index .Config.Labels "` + runLabel + `"}}`, name}, []string{"rm", "-fv", name}
	if kind == "network" {
		insp = []string{"network", "inspect", "-f", `{{index .Labels "` + runLabel + `"}}`, name}
		rm = []string{"network", "rm", name}
	}
	out, err := dockerBG(insp...)
	if err != nil {
		if absent(out) {
			return nil
		}
		return fmt.Errorf("inspect %s %s: %v", kind, name, err)
	}
	if out != token {
		return nil
	}
	if kind == "network" {
		eps, _ := dockerBG("network", "inspect", "-f", "{{range .Containers}}{{.Name}} {{end}}", name)
		for _, c := range strings.Fields(eps) {
			_, _ = dockerBG("network", "disconnect", "-f", name, c)
		}
	}
	if out, err := dockerBG(rm...); err != nil && !absent(out) {
		return fmt.Errorf("remove %s %s: %v: %s", kind, name, err, out[:min(len(out), 200)])
	}
	return nil
}

// sweepStale removes bouncer containers and networks of this prefix whose owner process is verifiably dead on this host. It is the recovery
// for a go test timeout or SIGKILL, which no handler can survive; only resources carrying the run label are considered.
func sweepStale(prefix string) {
	for _, kind := range []string{"container", "network"} {
		list, ins := []string{"ps", "-a", "--format", "{{.Names}}"}, "{{index .Config.Labels "
		if kind == "network" {
			list, ins = []string{"network", "ls", "--format", "{{.Name}}"}, "{{index .Labels "
		}
		names, _ := dockerBG(append(list, "--filter", "label="+runLabel)...)
		for _, n := range strings.Fields(names) {
			if !strings.HasPrefix(n, prefix+"-") {
				continue
			}
			f := `"` + dockerargs.LabelPID + `"}}|` + ins + `"` + dockerargs.LabelHost + `"}}|` + ins + `"` + dockerargs.LabelStart + `"}}|` + ins + `"` + runLabel + `"}}`
			cmd := []string{"inspect"}
			if kind == "network" {
				cmd = []string{"network", "inspect"}
			}
			out, err := dockerBG(append(cmd, "-f", ins+f, n)...)
			v := strings.Split(out, "|")
			if err != nil || len(v) < 4 || v[1] != dockerargs.HostID() || ownerAlive(v[0], v[2]) {
				continue
			}
			if err := removeOwned(kind, n, v[3]); err != nil {
				fmt.Fprintf(os.Stderr, "bouncer sweep: %v\n", err)
			}
		}
	}
}

func ownerAlive(pidStr, start string) bool {
	pid, err := strconv.Atoi(pidStr)
	if err != nil {
		return true
	}
	st, ok := dockerargs.ProcStart(pid)
	return ok && (start == "" || start == strconv.FormatInt(st, 10))
}

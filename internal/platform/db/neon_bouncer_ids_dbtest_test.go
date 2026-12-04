//go:build dbtest

package db_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

// bouncerRes names what startBouncer created, for the fault hook.
type bouncerRes struct{ CtrID, NetID, CtrName, NetName, PgName string }

// Test hooks: afterBouncerStart injects a failure once the container exists, nameSuffix lets a test force a name collision.
var (
	afterBouncerStart func(t *testing.T, r bouncerRes)
	nameSuffix        = func() string { return mustHex(6) }
	sigFatal          = []os.Signal{os.Interrupt, syscall.SIGTERM}
)

// bouncerPrefix is DRAQEN_TEST_CONTAINER_PREFIX when set, else dq-u55 (no trailing hyphen).
func bouncerPrefix() string {
	if p := os.Getenv("DRAQEN_TEST_CONTAINER_PREFIX"); p != "" {
		return p
	}
	return "dq-u55"
}

func mustHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("bouncer helper: no entropy: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// ownLabels mark a resource as created by this run: the testkit reaper labels plus a per-run token that every removal verifies first.
func ownLabels(token string) []string {
	l := []string{"--label", dockerargs.LabelKey + "=1", "--label", dockerargs.LabelPID + "=" + strconv.Itoa(os.Getpid()),
		"--label", dockerargs.LabelHost + "=" + dockerargs.HostID(), "--label", runLabel + "=" + token}
	if st, ok := dockerargs.ProcStart(os.Getpid()); ok {
		l = append(l, "--label", dockerargs.LabelStart+"="+strconv.FormatInt(st, 10))
	}
	return l
}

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

func dockerBG(args ...string) (string, error) {
	return docker(context.Background(), cleanupTimeout, args...)
}

func waitDocker() {
	done := make(chan struct{})
	go func() { inflight.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}

func absent(out string) bool {
	o := strings.ToLower(out)
	return strings.Contains(o, "no such") || strings.Contains(o, "not found")
}

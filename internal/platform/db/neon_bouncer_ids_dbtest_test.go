//go:build dbtest

package db_test

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"strconv"
	"syscall"
	"testing"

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

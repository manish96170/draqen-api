//go:build dbtest

package db_test

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

// Only resources of this prefix that carry the run label and whose owner is dead are swept (the recovery for a timeout or SIGKILL).
func TestBouncerSweepsDeadOwnersOnly(t *testing.T) {
	prefix, host := "dq-u102-"+mustHex(4), dockerargs.HostID()
	lab := func(pid int, token string) string {
		return "--label draqen-testkit=1 --label draqen-testkit-pid=" + strconv.Itoa(pid) + " --label draqen-testkit-host=" + host + " --label draqen-bouncer-run=" + token
	}
	dir := fakeDir(t)
	seed(t, dir, "ctr."+prefix+"-dead", "--network "+prefix+"-net-dead "+lab(4000000, "t1"))
	seed(t, dir, "net."+prefix+"-net-dead", lab(4000000, "t1"))
	seed(t, dir, "conn."+prefix+"-net-dead.pgfake", "")
	seed(t, dir, "ctr."+prefix+"-live", lab(os.Getpid(), "t2")+" --label draqen-testkit-start="+liveStart(t))
	seed(t, dir, "net."+prefix+"-net-live", lab(os.Getpid(), "t2")+" --label draqen-testkit-start="+liveStart(t))
	seed(t, dir, "ctr.other-dead", lab(4000000, "t3"))
	seed(t, dir, "ctr."+prefix+"-nolabel", "--label draqen-testkit=1")
	seed(t, dir, "ctr."+prefix+"-otherhost", strings.Replace(lab(4000000, "t4"), host, "elsewhere", 1))
	c := runChildIn(t, dir, []string{"DQ_U102_FAULT=skip", "DRAQEN_TEST_CONTAINER_PREFIX=" + prefix}, "", nil)
	got := strings.Join(c.left(t), " ")
	for _, gone := range []string{"ctr." + prefix + "-dead ", "net." + prefix + "-net-dead", "conn."} {
		if strings.Contains(got+" ", gone) {
			t.Fatalf("stale %s not swept: %s\n%s", gone, got, c.logs)
		}
	}
	for _, kept := range []string{"-live", "-net-live", "other-dead", "-nolabel", "-otherhost"} {
		if !strings.Contains(got, kept) {
			t.Fatalf("%s must be kept: %s\n%s", kept, got, c.logs)
		}
	}
}

func liveStart(t *testing.T) string {
	t.Helper()
	st, ok := dockerargs.ProcStart(os.Getpid())
	if !ok {
		t.Skip("no process start time")
	}
	return strconv.FormatInt(st, 10)
}

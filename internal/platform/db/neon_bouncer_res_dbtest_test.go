//go:build dbtest

package db_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeIn points docker at the fake for this test (in-process: res talks to the docker on PATH) and returns its state directory.
func fakeIn(t *testing.T, env ...string) string {
	t.Helper()
	dir := fakeDir(t)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("FAKE_STATE", dir)
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		t.Setenv(k, v)
	}
	return dir
}

func left(dir, pat string) []string { m, _ := filepath.Glob(filepath.Join(dir, pat)); return m }

// The create may succeed (or fail) with no usable output; the object is then found through the run token, with full ids (the fake
// truncates ids unless --no-trunc is given, as Docker does) and removed. A same-token object under another name is not ours to remove.
func TestResRecoversCreateWithoutUsableOutput(t *testing.T) {
	for _, tc := range []struct{ name, kind, env string }{
		{"net-ambiguous", "network", "NETFAIL=ambiguous"}, {"net-quiet", "network", "NETFAIL=quiet"},
		{"ctr-errafter", "container", "RUN=errafter"}, {"ctr-errafter-id-only", "container", "RUN=errafter"}, {"ctr-quiet", "container", "RUN=quiet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := fakeIn(t, tc.env)
			seed(t, dir, "net.n1", "ID="+strings.Repeat("a", 64)+" x")
			seed(t, dir, "ctr.someone-else", "ID="+strings.Repeat("b", 64)+" --label draqen-bouncer-run=tok")
			r := &res{kind: tc.kind, name: "dq-u102-r3-" + tc.name, token: "tok"}
			args := []string{"network", "create", "--label", "draqen-bouncer-run=tok", r.name}
			if tc.kind == "container" {
				args = []string{"run", "-d", "--name", r.name, "--network", "n1", "--label", "draqen-bouncer-run=tok", "img"}
				if strings.HasSuffix(tc.name, "id-only") { // no label to find it by: only the id printed before the error can
					args = []string{"run", "-d", "--name", r.name, "--network", "n1", "img"}
				}
			}
			_, _ = r.create(args...)
			if err := r.remove(); err != nil {
				t.Fatal(err)
			}
			if l := left(dir, "ctr.dq-*"); len(l) != 0 || len(left(dir, "net.dq-*")) != 0 || len(left(dir, "ctr.someone-else")) != 1 {
				t.Fatalf("remaining %v or the other object was removed", l)
			}
		})
	}
}

// A discovery that fails cannot prove absence: it is retried, and reported if it never succeeds; a successful empty list is not an error.
func TestResDiscoveryErrorIsReported(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		wantErr bool
	}{{"once", false}, {"always", true}} {
		t.Run(tc.mode, func(t *testing.T) {
			dir := fakeIn(t, "NETFAIL=ambiguous", "LSFAIL="+tc.mode)
			r := &res{kind: "network", name: "dq-u102-r3-net", token: "tok"}
			_, _ = r.create("network", "create", "--label", "draqen-bouncer-run=tok", r.name)
			err := r.remove()
			if (err != nil) != tc.wantErr || (len(left(dir, "net.*")) != 0) == !tc.wantErr || (tc.wantErr && !strings.Contains(err.Error(), "cannot establish")) {
				t.Fatalf("err %v, remaining %v", err, left(dir, "net.*"))
			}
		})
	}
	fakeIn(t)
	if err := (&res{kind: "network", name: "never-created", token: "tok"}).remove(); err != nil {
		t.Fatalf("an empty successful list must not be an error: %v", err)
	}
}

// If the proof of creation fails after the guards are registered, the child fails through the normal path and its cleanups still run.
func TestBouncerFailedProofStillCleans(t *testing.T) {
	c := runChild(t, []string{"DQ_U102_FAULT=skip", "NOCONNECT=1", "DRAQEN_TEST_CONTAINER_PREFIX=dq-u102-" + mustHex(4)}, "", nil)
	if !c.exited(1) || !strings.Contains(c.out, "NOT CREATED OR NOT CONNECTED") || len(c.left(t)) != 0 {
		t.Fatalf("outcome %v remaining %v:\n%s", c.err, c.left(t), c.out)
	}
}

// Commands starting while the signal path waits must neither panic nor be missed (a sync.WaitGroup panicked: "reused before previous Wait
// has returned"), and a waiter returns once the commands running at that moment have ended.
func TestInflightStartsRaceWaiters(t *testing.T) {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					beginDocker()
					endDocker()
				}
			}
		}()
	}
	for i := 0; i < 20000; i++ {
		waitDocker()
	}
	close(stop)
	wg.Wait()
	beginDocker()
	done := make(chan struct{})
	go func() { waitDocker(); close(done) }()
	select {
	case <-done:
		t.Fatal("waitDocker returned while a command was still running")
	case <-time.After(200 * time.Millisecond):
	}
	endDocker()
	<-done
}

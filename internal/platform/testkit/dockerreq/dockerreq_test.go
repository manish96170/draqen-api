package dockerreq

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestRequireFlagTurnsSkipIntoFailure(t *testing.T) {
	for _, c := range []struct{ env, want string }{{"1", "FAIL"}, {"", "SKIP"}} {
		cmd := exec.Command("go", "test", "-count=1", "-v", "-run", "^TestHelperProbe$", ".")
		cmd.Env = append(cmd.Environ(), "DQ_PROBE=1", "DRAQEN_TEST_REQUIRE_DOCKER="+c.env)
		out, _ := cmd.CombinedOutput()
		if !strings.Contains(string(out), "--- "+c.want+": TestHelperProbe") {
			t.Errorf("env %q: want %s, got\n%s", c.env, c.want, out)
		}
	}
}

func TestHelperProbe(t *testing.T) {
	if !probing() {
		t.Skip("probe only")
	}
	Unavailable(t, "no docker: %s", "probe")
}

func probing() bool { return os.Getenv("DQ_PROBE") == "1" }

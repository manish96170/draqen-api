package conformance

import (
	"os/exec"
	"strconv"
)

// UNVERIFIED: the tool version is not pinned and the flag names below were not run against a real installation (the harness has no network
// and no Python); verify them when the hook is first wired into a nightly job.
//
// Schemathesis (testing-strategy section 3 item 4) is an external Python tool. It is a documented hook, not a CI job of this repository: the
// harness builds the pinned command line and a nightly or local run executes it against a running `dq up` stack. No test starts it.

// SchemathesisChecks are the checks the strategy names. The "never 5xx" and "hidden resources answer 404" checks are custom checks of the
// nightly suite, not built in ones.
var SchemathesisChecks = []string{"not_a_server_error", "response_schema_conformance", "status_code_conformance", "content_type_conformance"}

// SchemathesisArgs returns the arguments of `st run`. seed is pinned in CI (the strategy text says --hypothesis-seed, the flag of schemathesis 3; current CLIs use --seed) and chosen at random in the nightly
// run; spec is the path of the merged contract and baseURL the server under test.
func SchemathesisArgs(spec, baseURL string, seed int64) []string {
	args := []string{"run", spec, "--url", baseURL, "--seed", strconv.FormatInt(seed, 10), "--checks"}
	return append(args, joinChecks(SchemathesisChecks))
}

func joinChecks(c []string) string {
	s := ""
	for i, v := range c {
		if i > 0 {
			s += ","
		}
		s += v
	}
	return s
}

// SchemathesisPath returns the path of the `st` executable, or false when it is not installed (the hook is then skipped).
func SchemathesisPath() (string, bool) {
	p, err := exec.LookPath("st")
	return p, err == nil
}

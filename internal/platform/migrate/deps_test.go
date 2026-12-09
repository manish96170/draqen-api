package migrate

import (
	"os/exec"
	"strings"
	"testing"
)

// migrate.Up runs the partition creator, so it must not link the request-side packages: the gate (package partitions/gate) pulls in db, apperr and authz,
// and events' own dbtests import migrate (an import cycle).
func TestMigrateDoesNotLinkTheRequestSidePackages(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, bad := range []string{"platform/db", "platform/apperr", "platform/authz", "platform/events", "partitions/gate"} {
		for _, line := range strings.Fields(string(out)) {
			if strings.HasSuffix(line, bad) {
				t.Errorf("migrate links %s", line)
			}
		}
	}
}

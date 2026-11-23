package migrate

import (
	"os"
	"strings"
	"testing"
)

// TestRepoPlatformEventsFileLoads: the U80 file loads as the runner loads it, after the schema file, expand-only, and creates every table.
func TestRepoPlatformEventsFileLoads(t *testing.T) {
	_, files, err := Load(os.DirFS("../../../db/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	var got *File
	prev := int64(0)
	for i := range files {
		if files[i].Module != "platform" {
			continue
		}
		if files[i].Version <= prev {
			t.Fatalf("platform files out of order at %s", files[i].Name)
		}
		prev = files[i].Version
		if files[i].Version == 20260101000100 {
			got = &files[i]
		}
	}
	if got == nil || got.Phase != Expand || got.NoTx {
		t.Fatalf("U80 file missing, not expand or notx: %+v", got)
	}
	if len(got.Down) != 0 {
		t.Fatalf("the file has a Down section %q: the runner would forget the record and the next Up would replay CREATE TABLE", got.Down)
	}
	up := strings.Join(got.Up, "\n")
	for _, w := range []string{"workspace_sync", "outbox", "outbox_relay_state", "change_log", "consumer_inbox", "audit_log", "audit_payloads", "ops.next_sync_id", "audit.write"} {
		if !strings.Contains(up, w) {
			t.Fatalf("migration does not mention %s", w)
		}
	}
	if strings.Contains(strings.ToLower(up), "drop ") {
		t.Fatal("an expand file must not drop anything")
	}
}

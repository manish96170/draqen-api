package roles

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// draqen_definer holds a SELECT policy on jobs for ops.claim_job_by_id (20260101000758), and PostgreSQL ORs policies: every other definer function that
// reads jobs.payload would see all workspaces through it unless its own SQL filters. Rule: a SECURITY DEFINER function that reads jobs and payload must
// filter by workspace (workspace_id IS NULL, or = the context workspace) in its text, or be listed here with the reason it is safe.
var jobsPayloadDefiners = map[string]string{
	"ops.claim_job_by_id": "addresses ONE row by id, returns the payload only with the outcome claimed, to the system role",
}

var (
	fnDef    = regexp.MustCompile(`(?is)CREATE\s+(?:OR\s+REPLACE\s+)?FUNCTION\s+([a-z_]+\.[a-z_]+)\s*\((.*?)\$(\w*)\$;`)
	jobsRead = regexp.MustCompile(`(?is)\bjobs\b.*\bpayload\b|\bpayload\b.*\bjobs\b`)
	wsFilter = regexp.MustCompile(`(?i)workspace_id\s*(IS\s+NULL|=|IS\s+NOT\s+DISTINCT\s+FROM)`)
)

// unfiltered returns the SECURITY DEFINER functions of sql that read jobs.payload with no workspace filter and no allowlist entry.
func unfiltered(sql string) (bad []string) {
	for _, m := range fnDef.FindAllStringSubmatch(sql, -1) {
		name, body := m[1], m[0]
		if !strings.Contains(strings.ToUpper(body), "SECURITY DEFINER") || !jobsRead.MatchString(body) {
			continue
		}
		if _, ok := jobsPayloadDefiners[name]; !ok && !wsFilter.MatchString(body) {
			bad = append(bad, name)
		}
	}
	return bad
}

func TestDefinerFunctionsReadingJobsPayloadFilterThemselves(t *testing.T) {
	files, err := filepath.Glob("../../db/migrations/*/*.sql")
	if err != nil || len(files) < 10 {
		t.Fatalf("migrations not found: %d %v", len(files), err)
	}
	seen := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "claim_job_by_id") || strings.Contains(string(b), "system_job_payload") {
			seen++
		}
		if bad := unfiltered(string(b)); len(bad) > 0 {
			t.Errorf("%s: SECURITY DEFINER function(s) %v read jobs.payload without a workspace filter (see definer_claim_by_id_read)", f, bad)
		}
	}
	if seen < 2 {
		t.Fatalf("the scan did not reach the known functions (%d files)", seen)
	}
}

func TestJobsPayloadScanFlagsAnUnfilteredDefiner(t *testing.T) {
	bad := `CREATE FUNCTION ops.peek(p uuid) RETURNS jsonb LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $f$
  SELECT payload FROM public.jobs WHERE id = p $f$;`
	if got := unfiltered(bad); len(got) != 1 || got[0] != "ops.peek" {
		t.Fatalf("unfiltered definer not flagged: %v", got)
	}
	ok := strings.Replace(bad, "WHERE id = p", "WHERE id = p AND workspace_id IS NULL", 1)
	if got := unfiltered(ok); len(got) != 0 {
		t.Fatalf("filtered definer flagged: %v", got)
	}
}

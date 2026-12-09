package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)

const awssdkRow = "internal/platform/adapters/awssdk -> github.com/aws/, env:AWS_ | reason: r | owner: o\n"

// tree writes fixture name -> relative path (the .go.txt fixtures become .go files) plus allow.txt, and runs the lint.
func tree(t *testing.T, files map[string]string, allow string) ([]finding, error) {
	t.Helper()
	root := t.TempDir()
	put := func(rel string, data []byte) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for rel, fixture := range files {
		data, err := os.ReadFile(filepath.Join("testdata", fixture+".go.txt"))
		if err != nil {
			t.Fatal(err)
		}
		put(rel, data)
	}
	put("allow.txt", []byte(allow))
	return run(root, "allow.txt", now)
}

func want(t *testing.T, files map[string]string, allow string, exp ...string) {
	t.Helper()
	got, err := tree(t, files, allow)
	if err != nil {
		t.Fatal(err)
	}
	var short []string
	for _, f := range got {
		short = append(short, fmt.Sprintf("%s:%d %s", f.File, f.Line, f.Rule))
	}
	if !reflect.DeepEqual(short, exp) {
		t.Fatalf("got\n%q\nwant\n%q", short, exp)
	}
}

func TestEachRuleFires(t *testing.T) {
	want(t, map[string]string{"internal/billing/a.go": "bad_aws"}, "",
		"internal/billing/a.go:6 aws-sdk", "internal/billing/a.go:10 env-aws")
	want(t, map[string]string{"internal/billing/b.go": "bad_gcp"}, "",
		"internal/billing/b.go:4 gcp-sdk", "internal/billing/b.go:5 gcp-api")
	want(t, map[string]string{"internal/billing/c.go": "bad_oci"}, "",
		"internal/billing/c.go:6 oci-sdk", "internal/billing/c.go:10 env-oci")
	want(t, map[string]string{"internal/billing/d.go": "bad_azure_minio"}, "",
		"internal/billing/d.go:4 azure-sdk", "internal/billing/d.go:5 minio-sdk")
	want(t, map[string]string{"cmd/server/e.go": "bad_lambda_env"}, "",
		"cmd/server/e.go:9 lambda-event", "cmd/server/e.go:10 env-gcp")
}

func TestMessageNamesFileLineRule(t *testing.T) {
	got, _ := tree(t, map[string]string{"internal/x/a.go": "bad_aws"}, "")
	if !strings.HasPrefix(got[0].String(), "internal/x/a.go:6: providerimports: aws-sdk: imports github.com/aws/aws-sdk-go-v2/aws outside the adapters") {
		t.Fatalf("message: %q", got[0])
	}
}

func TestCleanCodeIsClean(t *testing.T) {
	want(t, map[string]string{"internal/billing/a.go": "good_clean", "cmd/dq/main.go": "good_clean"}, "")
}

func TestTestFilesAreChecked(t *testing.T) {
	want(t, map[string]string{"internal/billing/a_test.go": "bad_aws"}, "",
		"internal/billing/a_test.go:6 aws-sdk", "internal/billing/a_test.go:10 env-aws")
}

func TestSkipsTestdataGitAndNodeModules(t *testing.T) {
	want(t, map[string]string{"internal/x/testdata/a.go": "bad_aws", ".git/a.go": "bad_aws", "deploy/cdk/node_modules/p/a.go": "bad_aws", "deploy/x.txt": "bad_aws"}, "")
}

func TestRepoClean(t *testing.T) {
	out, err := run("../../..", "tools/lint/providerimports/allow.txt", time.Now())
	if err != nil || len(out) != 0 {
		t.Fatalf("repo: err=%v findings=%q", err, out)
	}
}

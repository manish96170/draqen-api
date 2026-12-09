package main

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllowedAdapterIncludingTests(t *testing.T) {
	want(t, map[string]string{
		"internal/platform/adapters/awssdk/s3.go":      "good_adapter",
		"internal/platform/adapters/awssdk/s3_test.go": "good_adapter",
		"internal/platform/adapters/awssdk/sub/x.go":   "good_adapter",
	}, awssdkRow)
}

func TestAllowIsExactPackageScope(t *testing.T) {
	want(t, map[string]string{
		"internal/platform/adapters/awssdk/s3.go":  "good_adapter",
		"internal/platform/adapters/awssdkx/s3.go": "good_adapter",
		"internal/platform/adapters/gcp/s3.go":     "good_adapter",
		"internal/platform/adapters/s3.go":         "good_adapter",
	}, awssdkRow,
		"internal/platform/adapters/awssdkx/s3.go:6 aws-sdk", "internal/platform/adapters/awssdkx/s3.go:10 env-aws",
		"internal/platform/adapters/gcp/s3.go:6 aws-sdk", "internal/platform/adapters/gcp/s3.go:10 env-aws",
		"internal/platform/adapters/s3.go:6 aws-sdk", "internal/platform/adapters/s3.go:10 env-aws")
}

func TestAllowCoversOnlyItsItems(t *testing.T) {
	want(t, map[string]string{"internal/a/x.go": "bad_aws"}, "internal/a -> github.com/aws/ | reason: r | owner: o\n",
		"internal/a/x.go:10 env-aws")
}

func TestWildcardSegment(t *testing.T) {
	row := "internal/*/providers -> github.com/aws/, env:AWS_ | reason: r | owner: o\n"
	want(t, map[string]string{"internal/translation/providers/deepl/a.go": "bad_aws", "internal/translation/other/a.go": "bad_aws"}, row,
		"internal/translation/other/a.go:6 aws-sdk", "internal/translation/other/a.go:10 env-aws")
}

func TestUnusedEntryAndItemFail(t *testing.T) {
	got, err := tree(t, map[string]string{"internal/platform/adapters/awssdk/s3.go": "good_adapter"},
		awssdkRow+"# c\ninternal/gone -> github.com/minio/ | reason: r | owner: o\n")
	if err != nil || len(got) != 1 || !strings.Contains(got[0].String(), "allow.txt:3: providerimports: allow: unused allow entry internal/gone -> github.com/minio/") {
		t.Fatalf("got %q err %v", got, err)
	}
	got, _ = tree(t, map[string]string{"internal/a/x.go": "bad_gcp"}, "internal/a -> cloud.google.com/go, google.golang.org/api, github.com/aws/ | reason: r | owner: o\n")
	if len(got) != 1 || !strings.Contains(got[0].String(), "-> github.com/aws/ covers no finding") {
		t.Fatalf("unused item: %q", got)
	}
}

func TestAllowParseErrors(t *testing.T) {
	for name, row := range map[string]string{
		"no arrow":       "internal/a github.com/aws/ | reason: r | owner: o",
		"too broad":      "internal/a -> github.com/ | reason: r | owner: o",
		"not a provider": "internal/a -> github.com/jackc/ | reason: r | owner: o",
		"empty item":     "internal/a -> | reason: r | owner: o",
		"no reason":      "internal/a -> github.com/aws/ | owner: o",
		"no owner":       "internal/a -> github.com/aws/ | reason: r",
		"unknown field":  "internal/a -> github.com/aws/ | reason: r | owner: o | note: x",
		"dup field":      "internal/a -> github.com/aws/ | reason: r | reason: r | owner: o",
		"bad date":       "internal/a -> github.com/aws/ | reason: r | owner: o | expires: soon",
		"expired":        "internal/a -> github.com/aws/ | reason: r | owner: o | expires: 2026-12-08",
		"dotdot":         "internal/../a -> github.com/aws/ | reason: r | owner: o",
		"duplicate":      "internal/a -> github.com/aws/ | reason: r | owner: o\ninternal/a/ -> env:AWS_ | reason: r | owner: o",
	} {
		if _, err := tree(t, nil, row+"\n"); err == nil || !strings.Contains(err.Error(), "allow.txt:") {
			t.Errorf("%s: want an allow.txt:line error, got %v", name, err)
		}
	}
}

func TestExpiryOnItsLastDayStillValid(t *testing.T) {
	want(t, map[string]string{"internal/a/x.go": "bad_gcp"}, "internal/a -> cloud.google.com/go, google.golang.org/api | reason: r | owner: o | expires: 2026-12-09\n")
}

func TestMissingAllowFileIsAnError(t *testing.T) {
	if _, err := run(t.TempDir(), "allow.txt", now); err == nil {
		t.Fatal("a missing allow list must not pass silently")
	}
}

// TestRealAllowEntriesAreNarrow keeps allow.txt inside the locations of portability.md 7.4: one provider adapter directory,
// a feature providers directory, a billing provider, cmd/lambda, tools or deploy. A package such as internal/ is too broad.
func TestRealAllowEntriesAreNarrow(t *testing.T) {
	a, err := loadAllow("../../..", "tools/lint/providerimports/allow.txt", now)
	if err != nil || len(a) == 0 {
		t.Fatalf("allow.txt: %d entries, err=%v", len(a), err)
	}
	for _, e := range a {
		ok := false
		for _, pat := range []string{"internal/platform/adapters/*", "internal/*/providers/*", "internal/billing/*", "cmd/lambda", "tools", "deploy"} {
			m, _ := path.Match(pat, e.Pkg)
			ok = ok || m
		}
		if !ok || e.Pkg == "internal/platform/adapters/*" || strings.Contains(e.Pkg, "**") {
			t.Errorf("allow.txt:%d: %q is outside the locations portability.md 7.4 allows", e.Line, e.Pkg)
		}
	}
}

func TestLaneFilesAreLoaded(t *testing.T) {
	root := t.TempDir()
	row := "internal/a -> github.com/aws/ | reason: r | owner: o\n"
	for name, body := range map[string]string{"allow.txt": row, "allow.d/B.txt": strings.Replace(row, "internal/a", "internal/b", 1)} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a, err := loadAllow(root, "allow.txt", now)
	if err != nil || len(a) != 2 || a[1].File != "allow.d/B.txt" {
		t.Fatalf("want a base and a lane entry, got %d err=%v", len(a), err)
	}
}

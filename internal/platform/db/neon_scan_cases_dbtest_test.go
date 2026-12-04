//go:build dbtest

package db_test

import (
	"os"
	"path/filepath"
	"testing"
)

func put(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNeonScanDetection(t *testing.T) {
	hit := map[string]string{
		"deploy/a.conf":               "postgres://ep-fake-pooler.example.neon.tech/db",
		"config/b.conf":               "url=postgresql://fake:dummy@ep-fake.region.neon.tech/db",
		"c/d.sql":                     "'POSTGRES://fake@EP-FAKE.NEON.TECH/db'",
		"config/kv.conf":              "host=ep-fake.region.neon.tech dbname=db user=fake password=dummy",
		"config/kvq.conf":             "HOST = 'ep-fake.region.neon.tech' dbname=db",
		"config/enc.conf":             "postgres://fake:dummy@ep-fake.region.neon%2Etech/db",
		"config/param.conf":           "postgres://fake:dummy@localhost/db?host=ep-fake.region.neon.tech",
		"config/multi.conf":           "postgres://fake:dummy@localhost:5432,ep-fake.neon.tech:5432/db",
		"internal/app/config_test.go": "package app\nconst d = \"postgres://fake:dummy@ep-fake.region.neon.tech/db\"",
		"internal/platform/db/neon_smoke_redact_test.go": "postgres://u:p@ep-other.eu-central-1.aws.neon.tech/db",
	}
	for name, body := range hit {
		root := t.TempDir()
		put(t, root, name, body)
		if hits, err := scanNeonConnStrings(root); err != nil || len(hits) != 1 {
			t.Errorf("%s: hits=%v err=%v, want one hit", name, hits, err)
		}
	}
	clean := map[string]string{
		"config/database.conf": "postgres://fake:dummy@postgres.local/db?application_name=neon.tech",
		"x/readme.txt":         "no secrets here; neon.tech is a vendor name",
		"x/other.conf":         "host=postgres.local dbname=neon",
		"internal/platform/db/neon_smoke_redact_test.go": "postgres://u:p@ep-spike-123.eu-central-1.aws.neon.tech/db",
	}
	for name, body := range clean {
		root := t.TempDir()
		put(t, root, name, body)
		if hits, err := scanNeonConnStrings(root); err != nil || len(hits) != 0 {
			t.Errorf("%s: hits=%v err=%v, want clean", name, hits, err)
		}
	}
}

func TestNeonScanSymlinksAndErrors(t *testing.T) {
	outside := t.TempDir()
	put(t, outside, "o.txt", "postgres://fake:dummy@ep-fake.neon.tech/db")
	root := t.TempDir()
	put(t, root, "config/real/keep", "x")
	for link, target := range map[string]string{"config/linked": "real", "config/link.conf": filepath.Join(outside, "o.txt"), "config/dangling": "nowhere"} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	if hits, err := scanNeonConnStrings(root); err != nil || len(hits) != 0 {
		t.Errorf("symlinks must be skipped, never read: hits=%v err=%v", hits, err)
	}
	if os.Geteuid() == 0 {
		return
	}
	for _, rel := range []string{"private", "f.conf"} {
		root := t.TempDir()
		put(t, root, filepath.Join(rel, "x.conf"), "postgres://fake:dummy@ep-fake.neon.tech/db")
		target := filepath.Join(root, rel)
		if rel == "f.conf" {
			target = filepath.Join(target, "x.conf")
		}
		if err := os.Chmod(target, 0); err != nil {
			t.Fatal(err)
		}
		_, err := scanNeonConnStrings(root)
		_ = os.Chmod(target, 0o700)
		if err == nil {
			t.Errorf("%s unreadable: scan reported clean instead of failing", rel)
		}
	}
}

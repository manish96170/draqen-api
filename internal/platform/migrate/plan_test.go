package migrate

import (
	"errors"
	"strings"
	"testing"
)

func order(t *testing.T, fs map[string]string, applied []Record, contract bool) ([]string, error) {
	t.Helper()
	mods, files, err := Load(tree(fs))
	if err != nil {
		t.Fatal(err)
	}
	p, err := BuildPlan(mods, files, applied, contract)
	var out []string
	for _, f := range p {
		out = append(out, f.Module+"@"+itoa(f.Version))
	}
	return out, err
}

func TestPlanOrderIsModuleThenVersion(t *testing.T) {
	got, err := order(t, map[string]string{
		"issues/20260301000000_a.sql": up("issues", "expand", ""), "issues/20260102000000_b.sql": up("issues", "expand", ""),
		"ident/20260201000000_a.sql": up("ident", "expand", ""), "platform/20260101000000_s.sql": up("platform", "expand", ""),
	}, nil, false)
	want := "platform@20260101000000 ident@20260201000000 issues@20260102000000 issues@20260301000000"
	if err != nil || strings.Join(got, " ") != want {
		t.Fatalf("%v %v", got, err)
	}
}

func TestPlanSkipsAppliedAndContractWithoutFlag(t *testing.T) {
	fs := map[string]string{
		"platform/20260101000000_s.sql":          up("platform", "expand", ""),
		"platform/20260102000000_c.contract.sql": up("platform", "contract", "-- +depends: platform@20260101000000\n"),
	}
	got, _ := order(t, fs, nil, false)
	if len(got) != 1 {
		t.Fatalf("contract planned without the flag: %v", got)
	}
	if got, _ = order(t, fs, nil, true); len(got) != 2 {
		t.Fatalf("%v", got)
	}
	_, files, _ := Load(tree(fs))
	applied := []Record{record(files[0], "1.0.0", 1, false)}
	if got, _ = order(t, fs, applied, false); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestPlanOutOfOrderOnlyWhenNotApplied(t *testing.T) {
	fs := map[string]string{
		"platform/20260101000000_s.sql":  up("platform", "expand", ""),
		"issues/20260301000000_late.sql": up("issues", "expand", ""), "issues/20260201000000_early.sql": up("issues", "expand", ""),
	}
	_, files, _ := Load(tree(fs))
	var late File
	for _, f := range files {
		if f.Version == 20260301000000 {
			late = f
		}
	}
	got, err := order(t, fs, []Record{record(files[0], "1", 1, false), record(late, "1", 1, false)}, false)
	if err != nil || len(got) != 1 || got[0] != "issues@20260201000000" {
		t.Fatalf("an unapplied older version must still run: %v %v", got, err)
	}
}

func TestPlanDependencies(t *testing.T) {
	dep := func(d string) map[string]string {
		return map[string]string{
			"platform/20260101000000_s.sql": up("platform", "expand", ""), "ident/20260201000000_a.sql": up("ident", "expand", ""),
			"issues/20260301000000_a.sql": up("issues", "expand", "-- +depends: "+d+"\n"),
		}
	}
	if _, err := order(t, dep("ident@20260201000000"), nil, false); err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]string{"no file": "ident@20260209000000", "undeclared module": "issues@20260301000000, platform@20260101000000, zzz@20260101000000"} {
		if _, err := order(t, dep(d), nil, false); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	later := dep("ident@20260201000000")
	later["platform/20260101000000_s.sql"] = up("platform", "expand", "-- +depends: ident@20260201000000\n")
	if _, err := order(t, later, nil, false); err == nil {
		t.Error("a dependency that runs later must fail")
	}
}

func TestPlanChecksumAndDirtyAbort(t *testing.T) {
	fs := map[string]string{"platform/20260101000000_s.sql": up("platform", "expand", "")}
	_, files, _ := Load(tree(fs))
	rec := record(files[0], "1.0.0", 1, false)
	rec.Checksum = "deadbeef"
	_, err := order(t, fs, []Record{rec}, false)
	var ce *ChecksumError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "deadbeef") || strings.Contains(err.Error(), "CREATE TABLE") {
		t.Fatalf("checksum error expected without file content: %v", err)
	}
	dirty := record(files[0], "1.0.0", 1, true)
	if _, err = order(t, fs, []Record{dirty}, false); !errors.Is(err, ErrDirty) {
		t.Fatalf("%v", err)
	}
	gone := Record{Module: "platform", Version: 20250101000000, Name: "gone", Phase: Expand}
	if _, err = order(t, fs, []Record{gone}, false); !errors.Is(err, ErrMissingFile) {
		t.Fatalf("%v", err)
	}
}

func TestLoadRejectsStrayFiles(t *testing.T) {
	for name, extra := range map[string]string{"unknown module": "nomod/20260101000000_a.sql", "readme": "platform/README.md", "bad name": "platform/x.sql", "root file": "notes.txt"} {
		m := tree(map[string]string{"platform/20260101000000_s.sql": up("platform", "expand", "")})
		m[extra] = baseTree()["modules.yaml"]
		if _, _, err := Load(m); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	dup := tree(map[string]string{"platform/20260101000000_a.sql": up("platform", "expand", ""), "platform/20260101000000_b.sql": up("platform", "expand", "")})
	if _, _, err := Load(dup); err == nil {
		t.Error("duplicate version must fail")
	}
	gk := tree(map[string]string{"platform/20260101000000_a.sql": up("platform", "expand", ""), "issues/.gitkeep": ""})
	if _, _, err := Load(gk); err != nil {
		t.Errorf(".gitkeep must be allowed: %v", err)
	}
}

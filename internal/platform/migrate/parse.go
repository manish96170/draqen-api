package migrate

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

var (
	fileRE    = regexp.MustCompile(`^(\d{14})_([a-z0-9][a-z0-9_]*?)(\.contract)?\.sql$`)
	depRE     = regexp.MustCompile(`^([a-z][a-z0-9_]*)@(\d{14})$`)
	releaseRE = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
)

// ParseFile validates the name and headers of one file and splits its Up and Down sections. Anything that is not
// understood is an error: unknown or repeated markers, a module that differs from the folder, a phase that differs
// from the file name, statements outside the Up/Down sections, a Down section in a contract file.
func ParseFile(module, filename string, src []byte) (File, error) {
	m := fileRE.FindStringSubmatch(filename)
	if m == nil {
		return File{}, fmt.Errorf("migrate: %s: file name must be yyyymmddHHMMSS_name[.contract].sql", filename)
	}
	v, _ := strconv.ParseInt(m[1], 10, 64)
	if _, err := time.Parse("20060102150405", m[1]); err != nil {
		return File{}, fmt.Errorf("migrate: %s: version is not a valid timestamp", filename)
	}
	f := File{Module: module, Version: v, Name: m[2], Phase: Expand, Checksum: Checksum(src)}
	if m[3] != "" {
		f.Phase = Contract
	}
	res, err := sqlscan.Scan(string(src))
	if err != nil {
		return File{}, fmt.Errorf("migrate: %s: %w", filename, err)
	}
	if err := applyMarkers(&f, res, filename); err != nil {
		return File{}, err
	}
	for _, st := range res.Stmts {
		switch st.Section {
		case "up":
			f.Up = append(f.Up, st.Src)
		case "down":
			f.Down = append(f.Down, st.Src)
		default:
			return File{}, fmt.Errorf("migrate: %s:%d: statement outside `-- +goose Up`", filename, st.Line)
		}
	}
	if len(f.Up) == 0 {
		return File{}, fmt.Errorf("migrate: %s: no statements in the `-- +goose Up` section", filename)
	}
	if f.Phase == Contract && (len(f.Down) > 0 || len(f.Depends) == 0) {
		return File{}, fmt.Errorf("migrate: %s: a contract file has no Down section and must declare `-- +depends` on its expand files", filename)
	}
	return f, nil
}

func applyMarkers(f *File, res sqlscan.Result, name string) error {
	seen := map[string]bool{}
	var module, phase string
	hasUp := false
	for _, mk := range res.Markers {
		bad := func(msg string) error { return fmt.Errorf("migrate: %s:%d: %s", name, mk.Line, msg) }
		if mk.Key != "goose" && mk.Key != "depends" && seen[mk.Key] {
			return bad("repeated marker +" + mk.Key)
		}
		seen[mk.Key] = true
		if mk.Key != "goose" && mk.Stmts > 0 {
			return bad("marker +" + mk.Key + " must precede the first statement")
		}
		switch mk.Key {
		case "module":
			module = mk.Val
		case "phase":
			phase = mk.Val
		case "notx":
			if mk.Val != "" {
				return bad("+notx takes no value")
			}
			f.NoTx = true
		case "release":
			f.Release = mk.Val
		case "long-running":
			if strings.TrimSpace(mk.Val) == "" {
				return bad("+long-running needs a reason")
			}
		case "backfilled":
			f.Backfilled = mk.Val
		case "depends":
			deps, err := parseDeps(mk.Val)
			if err != nil {
				return bad(err.Error())
			}
			f.Depends = append(f.Depends, deps...)
		case "goose":
			up, err := gooseMarker(f, mk.Val)
			if err != nil {
				return bad(err.Error())
			}
			hasUp = hasUp || up
		default:
			return bad("unknown marker +" + mk.Key)
		}
	}
	switch {
	case module != f.Module:
		return fmt.Errorf("migrate: %s: `-- +module:` must equal the folder %q", name, f.Module)
	case phase != string(f.Phase):
		return fmt.Errorf("migrate: %s: `-- +phase:` must be %q (from the file name)", name, f.Phase)
	case !hasUp:
		return fmt.Errorf("migrate: %s: missing `-- +goose Up`", name)
	case f.Release != "" && !releaseRE.MatchString(f.Release):
		return fmt.Errorf("migrate: %s: +release must look like 1.4.0", name)
	}
	return nil
}

func gooseMarker(f *File, val string) (up bool, err error) {
	switch strings.ToLower(val) {
	case "up":
		return true, nil
	case "down":
	case "no transaction":
		f.NoTx = true
	default:
		err = errors.New("unknown goose marker")
	}
	return false, err
}

func parseDeps(val string) ([]Dep, error) {
	var out []Dep
	for _, p := range strings.Split(val, ",") {
		d := depRE.FindStringSubmatch(strings.TrimSpace(p))
		if d == nil {
			return nil, fmt.Errorf("depends entries look like module@yyyymmddHHMMSS")
		}
		ver, _ := strconv.ParseInt(d[2], 10, 64)
		out = append(out, Dep{d[1], ver})
	}
	return out, nil
}

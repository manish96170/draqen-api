package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// ModulesFile is the module list inside the migrations root.
const ModulesFile = "modules.yaml"

// Load reads modules.yaml and every migration file under root (db/migrations). Files appear in plan order: module
// topological order, then version. Unknown folders or files, duplicate versions and any parse error are errors.
func Load(root fs.FS) ([]Module, []File, error) {
	data, err := fs.ReadFile(root, ModulesFile)
	if err != nil {
		return nil, nil, fmt.Errorf("migrate: %w", err)
	}
	mods, err := LoadModules(data)
	if err != nil {
		return nil, nil, err
	}
	known := map[string]bool{ModulesFile: true}
	for _, m := range mods {
		known[m.Name] = true
	}
	top, err := fs.ReadDir(root, ".")
	if err != nil {
		return nil, nil, fmt.Errorf("migrate: %w", err)
	}
	for _, e := range top {
		if !known[e.Name()] {
			return nil, nil, fmt.Errorf("migrate: %q is not a module listed in modules.yaml", e.Name())
		}
	}
	var out []File
	for _, m := range mods {
		fl, err := loadModule(root, m.Name)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, fl...)
	}
	return mods, out, nil
}

func loadModule(root fs.FS, module string) ([]File, error) {
	ents, err := fs.ReadDir(root, module)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	var out []File
	seen := map[int64]bool{}
	for _, e := range ents {
		switch {
		case e.Name() == ".gitkeep" && !e.IsDir():
			continue
		case e.IsDir() || !strings.HasSuffix(e.Name(), ".sql"):
			return nil, fmt.Errorf("migrate: %s/%s: only .sql migration files are allowed", module, e.Name())
		}
		b, err := fs.ReadFile(root, module+"/"+e.Name())
		if err != nil {
			return nil, fmt.Errorf("migrate: %w", err)
		}
		f, err := ParseFile(module, e.Name(), b)
		if err != nil {
			return nil, err
		}
		if seen[f.Version] {
			return nil, fmt.Errorf("migrate: %s: duplicate version %d", module, f.Version)
		}
		seen[f.Version] = true
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

package main

import (
	"fmt"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// load reads db/migrations in runner order (module order from modules.yaml, then version). Every file is validated as the runner validates it
// and any problem is an error: the lint never skips a file it cannot read.
func load(root string) ([]srcFile, error) {
	dir := path.Join(root, "db", "migrations")
	data, err := os.ReadFile(path.Join(dir, migrate.ModulesFile))
	if err != nil {
		return nil, err
	}
	mods, err := migrate.LoadModules(data)
	if err != nil {
		return nil, err
	}
	var out []srcFile
	for _, m := range mods {
		ents, err := os.ReadDir(path.Join(dir, m.Name))
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		var mine []migrate.File
		byVer := map[int64]srcFile{}
		for _, e := range ents {
			if e.Name() == ".gitkeep" && !e.IsDir() {
				continue
			}
			rel := "db/migrations/" + m.Name + "/" + e.Name()
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
				return nil, fmt.Errorf("%s: only .sql migration files belong here", rel)
			}
			b, err := os.ReadFile(path.Join(dir, m.Name, e.Name()))
			if err != nil {
				return nil, err
			}
			f, err := migrate.ParseFile(m.Name, e.Name(), b)
			if err != nil {
				return nil, err
			}
			res, err := sqlscan.Scan(string(b))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", rel, err)
			}
			mine = append(mine, f)
			byVer[f.Version] = srcFile{rel, up(res.Stmts)}
		}
		sort.Slice(mine, func(i, j int) bool { return mine[i].Version < mine[j].Version })
		for _, f := range mine {
			out = append(out, byVer[f.Version])
		}
	}
	return out, nil
}

func up(sts []sqlscan.Stmt) []sqlscan.Stmt {
	var out []sqlscan.Stmt
	for _, s := range sts {
		if s.Section == "up" {
			out = append(out, s)
		}
	}
	return out
}

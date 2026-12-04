package main

import (
	"fmt"
	"os"
	"path"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// load reads db/migrations in runner order with the runner's own loader (migrate.Load: module order, then version; unknown entries,
// duplicate versions and any header error are errors). The lint never skips a file it cannot read.
func load(root string) ([]srcFile, error) {
	dir := path.Join(root, "db", "migrations")
	_, files, err := migrate.Load(os.DirFS(dir))
	if err != nil {
		return nil, err
	}
	var out []srcFile
	for _, f := range files {
		name := fmt.Sprintf("%014d_%s", f.Version, f.Name)
		if f.Phase == migrate.Contract {
			name += ".contract"
		}
		name += ".sql"
		rel := "db/migrations/" + f.Module + "/" + name
		b, err := os.ReadFile(path.Join(dir, f.Module, name)) //nolint:gosec // G304: dir is the lint's own migrations root and name comes from the parsed migration list
		if err != nil {
			return nil, err
		}
		res, err := sqlscan.Scan(string(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", rel, err)
		}
		out = append(out, srcFile{rel, up(res.Stmts)})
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

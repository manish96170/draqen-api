package ports

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const modulePlatform = "github.com/manish96170/draqen-api/internal/platform/"

var forbidden = []string{"github.com/aws/", "cloud.google.com/", "google.golang.org/", "github.com/oracle/", "github.com/Azure/", "github.com/minio/", "github.com/aws-"}

// TestNoProviderImports fails on any import in the ports tree (tests included) that is not the standard library or internal/platform.
func TestNoProviderImports(t *testing.T) {
	n := 0
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		n++
		for _, im := range f.Imports {
			path := strings.Trim(im.Path.Value, `"`)
			first, _, _ := strings.Cut(path, "/")
			std := !strings.Contains(first, ".")
			if !std && !strings.HasPrefix(path, modulePlatform) {
				t.Errorf("%s imports %s: only stdlib and internal/platform are allowed", p, path)
			}
			for _, bad := range forbidden {
				if strings.HasPrefix(path, bad) {
					t.Errorf("%s imports provider SDK %s", p, path)
				}
			}
			if path == "net" || strings.HasPrefix(path, "net/http") {
				t.Errorf("%s imports %s: ports make no network calls", p, path)
			}
		}
		return nil
	})
	if err != nil || n < 20 {
		t.Fatalf("scanned %d files, err=%v", n, err)
	}
}

package kb_test

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

const kbVisibilityImport = "github.com/manish96170/draqen-api/internal/kb/visibility"

// readerFile is deliberately a naming rule, not an inference about SQL or call sites.
func readerFile(base string) bool {
	for _, prefix := range []string{
		"get", "list", "read", "search", "suggest", "resolve", "home", "click", "public", "reader",
		"handler_get", "handler_list", "service_get", "service_list", "repo_get", "repo_list", "repo_read", "repo_search",
	} {
		if strings.HasPrefix(base, prefix) {
			return true
		}
	}
	return strings.HasSuffix(base, "_read.go")
}

func containsProtectedLiteral(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return !found
		}
		value, err := strconv.Unquote(lit.Value)
		found = err != nil || protectedKBName.MatchString(value)
		return !found
	})
	return found
}

func visibilityBuilderReferenced(f *ast.File) bool {
	var alias string
	for _, im := range f.Imports {
		path, err := strconv.Unquote(im.Path.Value)
		if err != nil || path != kbVisibilityImport {
			continue
		}
		alias = "visibility"
		if im.Name != nil {
			alias = im.Name.Name
		}
		if alias == "." || alias == "_" {
			return false
		}
	}
	if alias == "" {
		return false
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return !found
		}
		id, ok := sel.X.(*ast.Ident)
		if ok && id.Name == alias {
			switch sel.Sel.Name {
			case "Apply", "ApplyCategory", "Article", "Category":
				found = true
			}
		}
		return !found
	})
	return found
}

func readerFileViolations(f *ast.File, rel string) []string {
	var findings []string
	if anyMarker(f) {
		findings = append(findings, rel+": reader-named file cannot use // kb:authoring")
	}
	if containsProtectedLiteral(f) && !visibilityBuilderReferenced(f) {
		findings = append(findings, rel+": reader-named file with protected literal must import and reference a visibility builder")
	}
	return findings
}

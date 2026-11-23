package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// composes reports whether fn calls Compose(ctx, q, req) with the result bound to a name that is used again.
func composes(fn *ast.FuncDecl) bool {
	uses := map[*ast.Object]int{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Obj != nil {
			uses[id.Obj]++
		}
		return true
	})
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Rhs) != 1 {
			return true
		}
		c, ok := as.Rhs[0].(*ast.CallExpr)
		if !ok || len(c.Args) != 3 {
			return true
		}
		if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Compose" {
			if id, ok := as.Lhs[0].(*ast.Ident); ok && id.Obj != nil && uses[id.Obj] > 1 {
				found = true
			}
		}
		return true
	})
	return found
}

func checkFile(root, rel string, re *regexp.Regexp, tables map[string]string) ([]finding, error) {
	fset, file, err := lintkit.Parse(root, rel)
	if err != nil {
		return nil, err
	}
	var out []finding
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		hit := ""
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if x, ok := n.(*ast.BasicLit); ok {
				s, err := strconv.Unquote(x.Value)
				if x.Kind != token.STRING || err != nil || !selectRe.MatchString(s) || exempt.MatchString(s) {
					return true
				}
				if m := re.FindStringSubmatch(s); m != nil && hit == "" {
					hit = strings.ToLower(m[2])
				}
			}
			return true
		})
		if hit != "" && !composes(fn) {
			out = append(out, fmt.Sprintf("%s:%d: visibility: %s reads %s table %s without Composer.Compose",
				rel, fset.Position(fn.Pos()).Line, fn.Name.Name, tables[hit], hit))
		}
	}
	return out, nil
}

var (
	nameRe    = regexp.MustCompile(`(?m)^--\s*name:\s*(\w+)`)
	visiblere = regexp.MustCompile(`(?i)\bvisible_\w+`)
)

// checkSQLC checks the queries of one sqlc file: a read of a registered table needs a visible_* predicate
// or `-- visibility:exempt <reason>` (testing-strategy 5.4).
func checkSQLC(root, rel string, re *regexp.Regexp, tables map[string]string) ([]finding, error) {
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return nil, err
	}
	src := string(data)
	idx := nameRe.FindAllStringSubmatchIndex(src, -1)
	var out []finding
	for i, m := range idx {
		end := len(src)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		block := src[m[0]:end]
		hit := re.FindStringSubmatch(block)
		if hit == nil || !selectRe.MatchString(block) || exempt.MatchString(block) || visiblere.MatchString(block) {
			continue
		}
		t := strings.ToLower(hit[2])
		out = append(out, fmt.Sprintf("%s:%d: visibility: query %s reads %s table %s without a visible_* predicate",
			rel, strings.Count(src[:m[0]], "\n")+1, src[m[2]:m[3]], tables[t], t))
	}
	return out, nil
}

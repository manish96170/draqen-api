package kb_test

import (
	"go/ast"
	"go/token"
	"regexp"
	"strconv"
	"strings"
)

// dyn marks a part of a built string that the test cannot resolve (a variable, a call result, a field).
const dyn = "\x00"

var (
	readsArticles   = regexp.MustCompile(`(?i)\b(from|join)\s+("?public"?\.)?"?kb_articles\b`)
	readsCategories = regexp.MustCompile(`(?i)\b(from|join)\s+("?public"?\.)?"?kb_categories\b`)
	deletesFrom     = regexp.MustCompile(`(?i)\bdelete\s+from\s+("?public"?\.)?"?kb_(articles|categories)\b`)
	dynTable        = regexp.MustCompile(`(?i)\b(from|join)\s+("?public"?\.)?"?\x00`)
	isSelect        = regexp.MustCompile(`(?i)\bselect\b`)
	fmtVerb         = regexp.MustCompile(`%[-+# 0-9.*]*[a-zA-Z%]`)
)

// eval joins the literals of a string-building expression: literals, + chains, parentheses, in-file constants, fmt.Sprint* with its
// arguments substituted, and strings.Join of a literal list. Anything else becomes dyn.
func eval(e ast.Expr, consts map[string]string) string {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, _ := strconv.Unquote(x.Value)
			return s
		}
	case *ast.ParenExpr:
		return eval(x.X, consts)
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return eval(x.X, consts) + eval(x.Y, consts)
		}
	case *ast.Ident:
		if s, ok := consts[x.Name]; ok {
			return s
		}
	case *ast.CallExpr:
		return evalCall(x, consts)
	}
	return dyn
}

func evalCall(c *ast.CallExpr, consts map[string]string) string {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || len(c.Args) == 0 {
		return dyn
	}
	switch sel.Sel.Name {
	case "Sprintf":
		i := 0
		return fmtVerb.ReplaceAllStringFunc(eval(c.Args[0], consts), func(v string) string {
			if v == "%%" {
				return "%"
			}
			i++
			if i < len(c.Args) {
				return eval(c.Args[i], consts)
			}
			return dyn
		})
	case "Sprint", "Sprintln":
		var b strings.Builder
		for _, a := range c.Args {
			b.WriteString(eval(a, consts))
		}
		return b.String()
	case "Join":
		if cl, ok := c.Args[0].(*ast.CompositeLit); ok && len(c.Args) == 2 {
			parts := make([]string, 0, len(cl.Elts))
			for _, el := range cl.Elts {
				parts = append(parts, eval(el, consts))
			}
			return strings.Join(parts, eval(c.Args[1], consts))
		}
	}
	return dyn
}

// tables returns the guarded tables a query text reads ("a" articles, "c" categories) and whether the table name is unprovable.
func tables(text string) (kinds string, unprovable bool) {
	text = deletesFrom.ReplaceAllString(text, "")
	if readsArticles.MatchString(text) {
		kinds += "a"
	}
	if readsCategories.MatchString(text) {
		kinds += "c"
	}
	return kinds, isSelect.MatchString(text) && dynTable.MatchString(text)
}

// constsOf collects string constants and string variables with a literal initialiser of the file, by name.
func constsOf(f *ast.File) map[string]string {
	m := map[string]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		if vs, ok := n.(*ast.ValueSpec); ok && len(vs.Names) == len(vs.Values) {
			for i, nm := range vs.Names {
				if s := eval(vs.Values[i], m); !strings.Contains(s, dyn) {
					m[nm.Name] = s
				}
			}
		}
		return true
	})
	return m
}

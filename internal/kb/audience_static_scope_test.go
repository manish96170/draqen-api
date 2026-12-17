package kb_test

import (
	"go/ast"
	"go/token"
)

type query struct {
	text string
	pos  token.Pos
	stmt ast.Stmt
}

// pred is one call of a visibility predicate; names are the variables that carry its result or builder.
type pred struct {
	kind  string // "a" articles, "c" categories
	stmt  ast.Stmt
	names map[string]bool
}

type scope struct {
	queries []query
	preds   []pred
}

var predKinds = map[string]string{"Apply": "a", "Article": "a", "ApplyCategory": "c", "Category": "c"}

func isQueryRoot(n ast.Node, consts map[string]string) bool {
	switch x := n.(type) {
	case *ast.BasicLit:
		return x.Kind == token.STRING
	case *ast.BinaryExpr:
		return x.Op == token.ADD
	case *ast.CallExpr:
		if s, ok := x.Fun.(*ast.SelectorExpr); ok {
			switch s.Sel.Name {
			case "Sprintf", "Sprint", "Sprintln", "Join":
				return true
			}
		}
	case *ast.Ident:
		_, ok := consts[x.Name]
		return ok
	}
	return false
}

func curStmt(stack []ast.Node) ast.Stmt {
	for i := len(stack) - 1; i >= 0; i-- {
		if s, ok := stack[i].(ast.Stmt); ok {
			return s
		}
	}
	return nil
}

// analyse walks one function body. Nested function literals are not entered: each is analysed as its own scope.
func analyse(body ast.Node, vis string, consts map[string]string) *scope {
	sc := &scope{}
	var stack []ast.Node
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if isQueryRoot(n, consts) {
			sc.queries = append(sc.queries, query{eval(n.(ast.Expr), consts), n.Pos(), curStmt(stack)})
			return false
		}
		if c, ok := n.(*ast.CallExpr); ok {
			if p, ok := predOf(c, curStmt(stack), vis); ok {
				sc.preds = append(sc.preds, p)
			}
		}
		stack = append(stack, n)
		return true
	})
	return sc
}

func predOf(c *ast.CallExpr, st ast.Stmt, vis string) (pred, bool) {
	s, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || vis == "" || st == nil {
		return pred{}, false
	}
	id, ok := s.X.(*ast.Ident)
	kind := predKinds[s.Sel.Name]
	if !ok || id.Name != vis || kind == "" {
		return pred{}, false
	}
	p := pred{kind: kind, stmt: st, names: map[string]bool{}}
	if len(c.Args) > 0 {
		if b, ok := c.Args[0].(*ast.Ident); ok {
			p.names[b.Name] = true
		}
	}
	if as, ok := st.(*ast.AssignStmt); ok {
		for _, l := range as.Lhs {
			if i, ok := l.(*ast.Ident); ok {
				p.names[i.Name] = true
			}
		}
	}
	if ds, ok := st.(*ast.DeclStmt); ok {
		ast.Inspect(ds, func(x ast.Node) bool {
			if vs, ok := x.(*ast.ValueSpec); ok {
				for _, i := range vs.Names {
					p.names[i.Name] = true
				}
			}
			return true
		})
	}
	return p, true
}

// vouches reports whether p covers query q: same statement, or q's statement uses the builder or result variable of p.
func (p pred) vouches(q query) bool {
	if p.stmt == q.stmt {
		return true
	}
	used := false
	if q.stmt != nil {
		ast.Inspect(q.stmt, func(n ast.Node) bool {
			if i, ok := n.(*ast.Ident); ok && p.names[i.Name] {
				used = true
			}
			return !used
		})
	}
	return used
}

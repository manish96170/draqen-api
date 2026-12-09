package main

import (
	"fmt"
	"go/ast"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// rule is one forbidden thing; Key is what an allow item must start with to cover a finding of the rule.
type rule struct{ ID, Key string }

// rules is portability.md 7.4: provider SDK import prefixes, the API Gateway v2 Lambda event types and provider environment variables.
var rules = []rule{
	{"aws-sdk", "github.com/aws/"},
	{"gcp-sdk", "cloud.google.com/go"},
	{"gcp-api", "google.golang.org/api"},
	{"oci-sdk", "github.com/oracle/oci-go-sdk"},
	{"azure-sdk", "github.com/Azure/"},
	{"minio-sdk", "github.com/minio/"},
	{"lambda-event", "events:APIGatewayV2"},
	{"env-aws", "env:AWS_"},
	{"env-gcp", "env:GOOGLE_"},
	{"env-oci", "env:OCI_"},
}

type finding struct {
	File string
	Line int
	Rule string
	Key  string // what an allow item must prefix: the import path, events:<name> or env:<prefix>
	Msg  string
}

func (f finding) String() string {
	return fmt.Sprintf("%s:%d: providerimports: %s: %s", f.File, f.Line, f.Rule, f.Msg)
}

func byKey(key string) (rule, bool) {
	for _, r := range rules {
		if strings.HasPrefix(key, r.Key) {
			return r, true
		}
	}
	return rule{}, false
}

// scan reports every forbidden import, API Gateway v2 event selector and provider environment read in one parsed file.
func scan(rel string, root string) ([]finding, error) {
	fset, file, err := lintkit.Parse(root, rel)
	if err != nil {
		return nil, err
	}
	var out []finding
	add := func(line int, key, what string) {
		r, _ := byKey(key)
		out = append(out, finding{rel, line, r.ID, key, what + " outside the adapters; allow it only in tools/lint/providerimports/allow.txt"})
	}
	for _, s := range file.Imports {
		if p, err := strconv.Unquote(s.Path.Value); err == nil {
			if _, bad := byKey(p); bad {
				add(fset.Position(s.Pos()).Line, p, "imports "+p)
			}
		}
	}
	im := lintkit.ImportsOf(file)
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && strings.HasPrefix(x.Sel.Name, "APIGatewayV2") && strings.HasSuffix("/"+im.Pkg(id), "/events") {
				add(fset.Position(x.Pos()).Line, "events:"+x.Sel.Name, "uses "+id.Name+"."+x.Sel.Name)
			}
		case *ast.CallExpr:
			if key := envKey(im, x); key != "" {
				add(fset.Position(x.Pos()).Line, key, "reads a provider variable ("+key[4:]+"...) with os."+x.Fun.(*ast.SelectorExpr).Sel.Name)
			}
		}
		return true
	})
	return out, nil
}

// envKey returns env:<prefix> when call is os.Getenv or os.LookupEnv of a string literal starting with a provider prefix.
func envKey(im lintkit.Imports, call *ast.CallExpr) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) == 0 || (sel.Sel.Name != "Getenv" && sel.Sel.Name != "LookupEnv") {
		return ""
	}
	id, ok := sel.X.(*ast.Ident)
	lit, isLit := call.Args[0].(*ast.BasicLit)
	if !ok || !isLit || im.Pkg(id) != "os" {
		return ""
	}
	v, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	for _, r := range rules {
		if p, ok := strings.CutPrefix(r.Key, "env:"); ok && strings.HasPrefix(v, p) {
			return r.Key
		}
	}
	return ""
}

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

func checkFile(root, rel string, allow map[string]bool) []Violation {
	slash := filepath.ToSlash(rel)
	if allow[slash] {
		return nil
	}
	data, err := os.ReadFile(filepath.Clean(filepath.Join(root, rel)))
	if err != nil {
		return []Violation{{File: slash, Line: 1, Rule: "read", Msg: err.Error()}}
	}
	var out []Violation
	limit, kind := limitFor(rel)
	if n := countCode(string(data)); n > limit {
		out = append(out, Violation{File: slash, Line: 1, Rule: "file-length",
			Msg: kind + " has " + itoa(n) + " code lines, limit " + itoa(limit)})
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, parser.SkipObjectResolution)
	if err != nil {
		return append(out, Violation{File: slash, Line: 1, Rule: "parse", Msg: err.Error()})
	}
	return append(out, checkFuncs(slash, fset, file)...)
}

func checkFuncs(slash string, fset *token.FileSet, file *ast.File) []Violation {
	var out []Violation
	funcs := 0
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		funcs++
		start, end := fset.Position(fn.Pos()), fset.Position(fn.End())
		size := end.Line - start.Line + 1
		switch {
		case size > funcFail:
			out = append(out, Violation{File: slash, Line: start.Line, Rule: "func-length",
				Msg: fn.Name.Name + " has " + itoa(size) + " lines, limit " + itoa(funcFail)})
		case size > funcWarn:
			out = append(out, Violation{File: slash, Line: start.Line, Rule: "func-length", Warn: true,
				Msg: fn.Name.Name + " has " + itoa(size) + " lines, warn above " + itoa(funcWarn)})
		}
	}
	base := filepath.Base(slash)
	if (strings.HasPrefix(base, "util") || strings.HasPrefix(base, "helpers")) && funcs > dumpingFuncs {
		out = append(out, Violation{File: slash, Line: 1, Rule: "dumping-ground",
			Msg: "util/helpers files may hold at most " + itoa(dumpingFuncs) + " funcs"})
	}
	return out
}

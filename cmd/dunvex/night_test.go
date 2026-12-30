package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// The night is no matter of choice: the service starts it whatever its
// settings and its surroundings say.
func TestTheServiceAlwaysHasTheNight(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	night, ways := false, false
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "serve" {
			continue
		}
		for _, line := range fn.Body.List { // a line of serve itself, so under no condition
			switch line := line.(type) {
			case *ast.GoStmt:
				call, ok := line.Call.Fun.(*ast.SelectorExpr)
				night = night || ok && call.Sel.Name == "RunNightly"
			case *ast.AssignStmt:
				to, ok := line.Lhs[0].(*ast.SelectorExpr)
				ways = ways || ok && to.Sel.Name == "Ways"
			}
		}
	}
	if !night {
		t.Error("the service does not always start the nightly update")
	}
	if !ways {
		t.Error("the service has only the direct way to GitHub")
	}
}

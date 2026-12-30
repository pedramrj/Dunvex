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
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "serve" {
			continue
		}
		for _, line := range fn.Body.List { // a line of serve itself, so under no condition
			if g, ok := line.(*ast.GoStmt); ok {
				if call, ok := g.Call.Fun.(*ast.SelectorExpr); ok && call.Sel.Name == "RunNightly" {
					return
				}
			}
		}
	}
	t.Error("the service does not always start the nightly update")
}

package okwhip_auth

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// Every auth endpoint must send no-store / no-referrer, either directly via
// noStore or through a helper that does (start, redirect).
func TestEveryHandlerSetsPrivacyHeaders(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "auth.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	helpers := map[string]bool{"noStore": true, "start": true, "redirect": true}
	handlers := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || !fn.Name.IsExported() {
			continue
		}
		handlers++
		found := false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch f := call.Fun.(type) {
			case *ast.Ident:
				found = found || helpers[f.Name]
			case *ast.SelectorExpr:
				found = found || helpers[f.Sel.Name]
			}
			return true
		})
		if !found {
			t.Errorf("%s does not set no-store/no-referrer headers", fn.Name.Name)
		}
	}
	if handlers != 12 {
		t.Fatalf("expected 12 auth handlers, found %d", handlers)
	}
}

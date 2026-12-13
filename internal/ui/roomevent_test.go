package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// TestRoomEventLongCasesAreMethods pins the M2.4d refactor (C1):
// roomEvent's RoomsListed, SignedIn and StateChanged cases each hand the
// event to one method, so the reconnect states grow in roomsState, not
// in the switch. The goldens pin that the behavior did not change.
func TestRoomEventLongCasesAreMethods(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "rooms.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"RoomsListed":  "roomsListed",
		"SignedIn":     "roomsSignedIn",
		"StateChanged": "roomsState",
	}
	var fn *ast.FuncDecl
	for _, d := range f.Decls {
		if d, ok := d.(*ast.FuncDecl); ok && d.Name.Name == "roomEvent" && d.Recv != nil {
			fn = d
		}
	}
	if fn == nil {
		t.Fatal("rooms.go has no roomEvent method")
	}
	seen := map[string]bool{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		cc, ok := n.(*ast.CaseClause)
		if !ok || len(cc.List) != 1 {
			return true
		}
		sel, ok := cc.List[0].(*ast.SelectorExpr)
		if !ok {
			return true
		}
		method, ok := want[sel.Sel.Name]
		if !ok {
			return true
		}
		seen[sel.Sel.Name] = true
		if got := caseCall(cc.Body); got != method {
			t.Errorf("case client.%s: body is not one call of %s (got %q, %d statements)",
				sel.Sel.Name, method, got, len(cc.Body))
		}
		return true
	})
	for c := range want {
		if !seen[c] {
			t.Errorf("roomEvent has no case client.%s", c)
		}
	}
}

// caseCall returns the method name a case body of one statement calls
// (as `x.m(...)` or `return x.m(...)`), or "" for any other body.
func caseCall(body []ast.Stmt) string {
	if len(body) != 1 {
		return ""
	}
	var e ast.Expr
	switch s := body[0].(type) {
	case *ast.ExprStmt:
		e = s.X
	case *ast.ReturnStmt:
		if len(s.Results) != 1 {
			return ""
		}
		e = s.Results[0]
	default:
		return ""
	}
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return ""
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	return sel.Sel.Name
}

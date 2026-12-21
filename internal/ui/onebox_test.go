package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestOneBoxDrawer holds that one function draws every framed box over
// the shell's lines (the 2026-12-20 repo health review, #4): only it
// takes a box corner from the glyph set (tl, tr, bl, br) or lays a row
// over a line with take, so the help, the switcher, the mute menu, the
// completion popup and a new popup share one frame. A function counts
// with the closures inside it, and so does a package-level value such as
// var drawX = func(...). It fails when none is found, so that a
// rename cannot make it pass by seeing nothing.
func TestOneBoxDrawer(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	found := map[string][]string{} // function → what it does, with its place
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		look := func(key string, body ast.Node) {
			ast.Inspect(body, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch sel.Sel.Name {
				case "tl", "tr", "bl", "br":
					found[key] = append(found[key], fset.Position(sel.Pos()).String()+" corner "+sel.Sel.Name)
				case "take":
					found[key] = append(found[key], fset.Position(sel.Pos()).String()+" lays a row with take")
				}
				return true
			})
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Body != nil {
					look(name+":"+funcName(d), d.Body)
				}
			case *ast.GenDecl:
				// A package-level value, such as var drawX = func(...).
				for _, sp := range d.Specs {
					vs, ok := sp.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, v := range vs.Values {
						key := name + ":var"
						if i < len(vs.Names) {
							key = name + ":" + vs.Names[i].Name
						}
						look(key, v)
					}
				}
			}
		}
	}
	if len(found) == 0 {
		t.Fatal("no function draws a box: the test no longer sees the drawer (renamed glyphs or take?)")
	}
	if len(found) > 1 {
		var keys []string
		for k := range found {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			t.Errorf("%s draws a box (%s)", k, found[k][0])
		}
		t.Errorf("%d functions draw a framed box; want one, which the others call", len(found))
	}
}

func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	var b strings.Builder
	switch x := fn.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			b.WriteString("(*" + id.Name + ").")
		}
	case *ast.Ident:
		b.WriteString(x.Name + ".")
	}
	return b.String() + fn.Name.Name
}

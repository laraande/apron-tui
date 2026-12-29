package ui

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// C5 (M4.1e1, B4, docs/briefs/M4.1e1.md): pictureNames learns what a hint
// means from how the hints were made (viewForms), and reads no hint's text:
// it names no string and calls nothing of the strings package.
func TestPictureNamesReadsNoText(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "viewpicture.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "pictureNames" {
			continue
		}
		seen = true
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if n.Kind == token.STRING {
					t.Errorf("pictureNames names %s", n.Value)
				}
			case *ast.Ident:
				if n.Name == "strings" {
					t.Error("pictureNames reads a hint's text")
				}
			}
			return true
		})
	}
	if !seen {
		t.Error("no pictureNames")
	}
}

// C5: the count of the forms that name the move and Enter, in each state of
// a picture; other hints in the picture's place name nothing.
func TestPictureNamesCount(t *testing.T) {
	m := sized(t, 100, 20, bigSize)
	check := func(step string, want int) {
		t.Helper()
		if got := m.pictureNames(modeView, m.viewHints(m.glyphs())); got != want {
			t.Errorf("%s: %d forms name all, want %d: %q", step, got, want, m.viewHints(m.glyphs()))
		}
	}
	check("whole", 3)
	keys(m, "enter")
	check("full width", 4)
	if got := m.pictureNames(modeView, []string{"Esc back"}); got != 0 {
		t.Errorf("other hints: %d", got)
	}
	loading, _ := viewShell(t, Options{}, 100, 30, largeSize, "a", "b")
	m = loading
	keys(m, "v")
	check("loading", 0)
	viewFail(t, m, errors.New("no answer"))
	check("failed", 3)
}

package ui

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

// noImports gives every import as an empty package: the draft's fields are
// this package's own, so the check needs no other.
type noImports struct{}

func (noImports) Import(path string) (*types.Package, error) {
	p := types.NewPackage(path, path[max(0, len(path)-1):])
	p.MarkComplete()
	return p, nil
}

// draftWrites are the places in files, but draft.go, that assign the
// draft's text or cursor, copy into the text, take their address, or make a
// draftText of parts.
func draftWrites(t *testing.T, fset *token.FileSet, files []*ast.File) []string {
	t.Helper()
	info := &types.Info{Selections: map[*ast.SelectorExpr]*types.Selection{}, Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Importer: noImports{}, Error: func(error) {}}
	pkg, _ := conf.Check("ui", fset, files, info)
	fields := map[types.Object]bool{}
	text := pkg.Scope().Lookup("draftText")
	st := text.Type().Underlying().(*types.Struct)
	for i := range st.NumFields() {
		if f := st.Field(i); f.Name() == "draft" || f.Name() == "back" {
			fields[f] = true
		}
	}
	for _, name := range []string{"Shell", "draftState"} {
		st := pkg.Scope().Lookup(name).Type().Underlying().(*types.Struct)
		for i := range st.NumFields() {
			if f := st.Field(i); types.Identical(f.Type(), text.Type()) {
				fields[f] = true
			}
		}
	}
	if len(fields) != 4 {
		t.Fatalf("%d fields found, want draft, back, Shell.draftText and draftState.text", len(fields))
	}
	var found []string
	check := func(e ast.Expr) {
		for {
			switch x := e.(type) {
			case *ast.ParenExpr:
				e = x.X
				continue
			case *ast.IndexExpr:
				e = x.X
				continue
			case *ast.StarExpr: // through a pointer to a draftText
				if tv, ok := info.Types[x]; ok && types.Identical(tv.Type, text.Type()) {
					found = append(found, fset.Position(x.Pos()).String())
				}
			case *ast.SliceExpr:
				e = x.X
				continue
			case *ast.SelectorExpr:
				if s := info.Selections[x]; s != nil && fields[s.Obj()] {
					found = append(found, fset.Position(x.Pos()).String())
				}
			}
			return
		}
	}
	for _, f := range files {
		if fset.Position(f.Pos()).Filename == "draft.go" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				for _, e := range x.Lhs {
					check(e)
				}
			case *ast.IncDecStmt:
				check(x.X)
			case *ast.RangeStmt:
				if x.Key != nil {
					check(x.Key)
				}
				if x.Value != nil {
					check(x.Value)
				}
			case *ast.CallExpr:
				if f, ok := x.Fun.(*ast.Ident); ok && f.Name == "copy" && len(x.Args) > 0 {
					check(x.Args[0])
				}
			case *ast.UnaryExpr:
				// &m.draftText is the type itself, with its methods.
				if s, ok := x.X.(*ast.SelectorExpr); ok && x.Op == token.AND {
					if sel := info.Selections[s]; sel != nil && !types.Identical(sel.Obj().Type(), text.Type()) {
						check(x.X)
					}
				}
			case *ast.CompositeLit:
				if tv, ok := info.Types[x]; ok && types.Identical(tv.Type, text.Type()) && len(x.Elts) > 0 {
					found = append(found, fset.Position(x.Pos()).String())
				}
			}
			return true
		})
	}
	return found
}

// The draft's text and cursor are changed in draft.go alone, through
// draftText's methods (M4.1b).
func TestDraftChangedInOneFile(t *testing.T) {
	bp, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range bp.GoFiles {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	for _, at := range draftWrites(t, fset, files) {
		t.Errorf("%s: the draft is changed outside draft.go", at)
	}
	// The check sees each form of a change.
	forms := []string{
		`m.draft = nil`, `m.back = 0`, `m.back++`, `m.draft[0] = 'a'`, `m.draft, m.inTop = nil, 0`,
		`_ = &m.draft`, `_ = &m.back`, `m.draftText = draftText{}`, `d.text.draft = nil`, `d.text = m.draftText`,
		`m.slash.aside.text.back = 1`, `m.drafts[m.cur] = draftState{text: draftText{back: 1}}`,
		`for m.back = range 3 {}`, `into := &m.draftText; *into = textOf(nil)`, `copy(m.draft, m.draft[1:])`,
	}
	for _, form := range forms {
		extra, err := parser.ParseFile(fset, "extra.go", "package ui\nfunc extra(m *Shell, d *draftState) {\n"+form+"\n}\n", 0)
		if err != nil {
			t.Fatal(err)
		}
		if found := draftWrites(t, fset, append(slices.Clip(files), extra)); len(found) == 0 {
			t.Errorf("%q is not seen", form)
		}
	}
}

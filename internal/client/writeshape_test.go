package client

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeMethods are the methods that make a type a write (outbox.go's write
// interface, docs/DESIGN.md §5.4). The test finds the writes through the
// interface itself (types.Implements), so a write that has some of them
// from an embedded type is one; writeMethods only checks that the
// interface is still the one the test was written for.
var writeMethods = []string{"method", "queue", "creates", "check", "build"}

// TestWriteEndsAreMethods pins that a write is one type: the outbox's step
// and its replies never tell the writes apart by their types, and what is
// particular to a write (how its result and its error end it, what it
// reports, its capability) is a method of the write (the write interface
// and the interfaces beside it in outbox.go; docs/DESIGN.md §5.4). It
// holds, for the package's non-test files:
//
//   - the file that declares the write interface declares no write;
//   - a type assertion or a type switch to a write is only in the file
//     that declares that write;
//   - a function (or a package-level variable) with such a test is used,
//     called or not, only from its own file.
func TestWriteEndsAreMethods(t *testing.T) {
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = f
	}

	// Types, to tell one function or type from another of the same name.
	var list []*ast.File
	for _, f := range files {
		list = append(list, f)
	}
	info := &types.Info{
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
		Types: map[ast.Expr]types.TypeAndValue{},
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check("client", fset, list, info)
	if err != nil {
		t.Fatal(err)
	}

	// The write interface, and the file that declares it.
	wobj := pkg.Scope().Lookup("write")
	if wobj == nil {
		t.Fatal("no write interface found")
	}
	iface, ok := wobj.Type().Underlying().(*types.Interface)
	if !ok {
		t.Fatal("write is not an interface")
	}
	for _, m := range writeMethods {
		if obj, _, _ := types.LookupFieldOrMethod(wobj.Type(), false, pkg, m); obj == nil {
			t.Fatalf("the write interface has no method %s", m)
		}
	}
	ifaceFile := fset.Position(wobj.Pos()).Filename

	// The writes: each named type of the package, not an interface, that
	// implements write (itself or as a pointer), and the file that
	// declares it.
	writes := map[*types.TypeName]string{}
	for _, n := range pkg.Scope().Names() {
		tn, ok := pkg.Scope().Lookup(n).(*types.TypeName)
		if !ok || types.IsInterface(tn.Type()) {
			continue
		}
		if types.Implements(tn.Type(), iface) || types.Implements(types.NewPointer(tn.Type()), iface) {
			writes[tn] = fset.Position(tn.Pos()).Filename
		}
	}
	if len(writes) < 6 {
		t.Fatalf("found %d writes, want at least 6: the test no longer sees them", len(writes))
	}
	for tn, file := range writes {
		if file == ifaceFile {
			t.Errorf("%s: the write %s is declared beside the write interface; give it its own file", ifaceFile, tn.Name())
		}
	}

	// writeOf is the write that the type expression e names (T or *T), nil
	// for none.
	writeOf := func(e ast.Expr) *types.TypeName {
		tv, ok := info.Types[e]
		if !ok || !tv.IsType() {
			return nil
		}
		typ := tv.Type
		if p, ok := typ.(*types.Pointer); ok {
			typ = p.Elem()
		}
		named, ok := typ.(*types.Named)
		if !ok {
			return nil
		}
		if _, ok := writes[named.Obj()]; !ok {
			return nil
		}
		return named.Obj()
	}

	// Each top-level declaration with a type test, in any function body or
	// function literal it holds, and the writes it tests: a function or
	// method, or the package-level variables of a var declaration.
	type tester struct {
		file, name string
		obj        types.Object
		pos        token.Position
	}
	var testers []tester
	for name, f := range files {
		for _, d := range f.Decls {
			var objs []types.Object
			switch d := d.(type) {
			case *ast.FuncDecl:
				objs = []types.Object{info.Defs[d.Name]}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if vs, ok := s.(*ast.ValueSpec); ok {
						for _, id := range vs.Names {
							if obj := info.Defs[id]; obj != nil {
								objs = append(objs, obj)
							}
						}
					}
				}
			}
			ast.Inspect(d, func(n ast.Node) bool {
				var typs []ast.Expr
				switch n := n.(type) {
				case *ast.TypeAssertExpr:
					if n.Type != nil {
						typs = []ast.Expr{n.Type}
					}
				case *ast.TypeSwitchStmt:
					for _, c := range n.Body.List {
						typs = append(typs, c.(*ast.CaseClause).List...)
					}
				}
				for _, e := range typs {
					tn := writeOf(e)
					if tn == nil {
						continue
					}
					pos := fset.Position(e.Pos())
					where := "a package-level declaration"
					if len(objs) > 0 {
						where = objs[0].Name()
					}
					if writes[tn] != name {
						t.Errorf("%s: %s tests for the write %s, declared in %s: make it a method of the write", pos, where, tn.Name(), writes[tn])
					}
					for _, obj := range objs {
						testers = append(testers, tester{name, obj.Name(), obj, pos})
					}
				}
				return true
			})
		}
	}

	// Their uses from other files: a call, or the function or variable
	// taken as a value.
	for id, obj := range info.Uses {
		name := fset.Position(id.Pos()).Filename
		for _, tt := range testers {
			if obj == tt.obj && tt.file != name {
				t.Errorf("%s: uses %s, which tests a write's type (%s): make it a method of the write", fset.Position(id.Pos()), tt.name, tt.pos)
			}
		}
	}
}

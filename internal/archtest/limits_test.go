package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The size and count limits (docs/DESIGN.md §4.6, "Memory limits") are
// each enforced in their own package, under §2's import rules; DESIGN
// keeps the one table of them. TestDesignLimitsNameConstants checks that
// the table names, on every row, the constant that holds the limit and
// the test that goes one past it, and that each exists, so a renamed or
// removed constant, or a limit with no test at its edge, fails here.
//
// The block is DESIGN's lines from the one starting "**Memory limits**"
// to the next heading or "---" line. Every table in it has a "Constant"
// and a "Test" column:
//
//   - Constant: one or more backticked references, `pkg.Name` (a
//     top-level const or var) or `pkg.Type.Field` (a struct field), where
//     pkg is the base name of a directory under internal/ or cmd/
//     (`store.Limits.Rooms`, `apron-tui.maxToken`), declared in one of
//     its non-test files. Or "(planned)", for a limit of code not built
//     yet, whose Test cell is "(planned)" too.
//   - Test: one or more backticked `TestX`, each a func declared in a
//     _test.go file under internal/ or cmd/.
//
// Not checked: that the Limit cell's value is the constant's value, and
// that every limit in the code has a row (knownLimits pins the ones the
// chore named, so a table that lost them, or a parse that finds nothing,
// fails).

// knownLimits are references the table must hold: one per table, and the
// limits the BACKLOG chore "One table of the size and count limits"
// named.
var knownLimits = []string{
	"store.Limits.RecordBytes",
	"store.Limits.Rooms",
	"client.BufferMax",
	"client.maxMuteIDBytes",
	"ui.maxDraft",
	"ui.compRooms",
	"ui.compPeople",
	"ui.compServerMax",
	"client.maxOldIDs",
	"apron-tui.maxToken",
	"config.maxFile",
	"auth.accountLimit",
	"persist.positionsLimit",
	"debuglog.MaxSize",
	"client.ReadLimit",
}

const planned = "(planned)"

var (
	limitRef  = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[A-Za-z_][A-Za-z0-9_]*){1,2}$`)
	testRef   = regexp.MustCompile("^Test[A-Za-z0-9_]*$")
	backticks = regexp.MustCompile("`([^`]+)`")
)

// goDecls is what limitsProblems looks references up in.
type goDecls struct {
	// names maps a package's base name to its top-level const and var
	// names, and its struct fields as "Type.Field"; nil for a base name
	// more than one directory has.
	names map[string]map[string]bool
	tests map[string]bool // test funcs, in any package
}

// limitRow is one table row, by column name.
type limitRow struct {
	line  int
	cells map[string]string
}

// limitTables returns the rows of the tables in DESIGN's "Memory limits"
// block, and how many tables there are.
func limitTables(text string) (rows []limitRow, tables int, problems []string) {
	lines := strings.Split(text, "\n")
	start := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "**Memory limits**") })
	if start < 0 {
		return nil, 0, []string{`no line starts with "**Memory limits**"`}
	}
	var header []string
	for i := start + 1; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, "#") || l == "---" {
			break
		}
		if !strings.HasPrefix(l, "|") {
			header = nil
			continue
		}
		cells := splitRow(l)
		switch {
		case header == nil:
			header = cells
			tables++
			for _, col := range []string{"Constant", "Test"} {
				if !slices.Contains(header, col) {
					problems = append(problems, fmt.Sprintf("line %d: the table has no %q column", i+1, col))
				}
			}
		case isRule(cells):
		default:
			r := limitRow{line: i + 1, cells: map[string]string{}}
			for k, c := range cells {
				if k < len(header) {
					r.cells[header[k]] = c
				}
			}
			rows = append(rows, r)
		}
	}
	return rows, tables, problems
}

// splitRow splits a table line at its unescaped bars.
func splitRow(l string) []string {
	l = strings.TrimSpace(l)
	l = strings.TrimPrefix(l, "|")
	l = strings.TrimSuffix(l, "|")
	var cells []string
	var b strings.Builder
	for i := 0; i < len(l); i++ {
		switch {
		case l[i] == '\\' && i+1 < len(l) && l[i+1] == '|':
			b.WriteByte('|')
			i++
		case l[i] == '|':
			cells = append(cells, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteByte(l[i])
		}
	}
	return append(cells, strings.TrimSpace(b.String()))
}

func isRule(cells []string) bool {
	return !slices.ContainsFunc(cells, func(c string) bool { return strings.Trim(c, "-: ") != "" })
}

// limitsProblems checks DESIGN's text against decls.
func limitsProblems(text string, decls goDecls) []string {
	rows, tables, problems := limitTables(text)
	if rows == nil && tables == 0 && problems != nil {
		return problems // no block
	}
	if tables < 3 {
		problems = append(problems, fmt.Sprintf("found %d tables in the block; want the byte, count and file tables", tables))
	}
	seen := map[string]bool{}
	for _, r := range rows {
		c, ok := r.cells["Constant"]
		if !ok {
			continue // the table's missing column is reported once
		}
		tc := r.cells["Test"]
		if c == planned {
			if tc != planned {
				problems = append(problems, fmt.Sprintf("line %d: a (planned) limit has the Test %q; want (planned)", r.line, tc))
			}
			continue
		}
		refs := limitCells(c)
		if len(refs) == 0 {
			problems = append(problems, fmt.Sprintf("line %d: the Constant cell %q names no `pkg.Name`", r.line, c))
		}
		for _, ref := range refs {
			seen[ref] = true
			if p := refProblem(ref, decls); p != "" {
				problems = append(problems, fmt.Sprintf("line %d: %s", r.line, p))
			}
		}
		tests := limitCells(tc)
		if len(tests) == 0 {
			problems = append(problems, fmt.Sprintf("line %d: the Test cell %q names no `TestX`", r.line, tc))
		}
		for _, name := range tests {
			switch {
			case !testRef.MatchString(name):
				problems = append(problems, fmt.Sprintf("line %d: %q is not a test name", r.line, name))
			case !decls.tests[name]:
				problems = append(problems, fmt.Sprintf("line %d: no _test.go file declares func %s", r.line, name))
			}
		}
	}
	for _, k := range knownLimits {
		if !seen[k] {
			problems = append(problems, fmt.Sprintf("no row names `%s`", k))
		}
	}
	return problems
}

func limitCells(cell string) []string {
	var out []string
	for _, m := range backticks.FindAllStringSubmatch(cell, -1) {
		out = append(out, m[1])
	}
	return out
}

func refProblem(ref string, decls goDecls) string {
	if !limitRef.MatchString(ref) {
		return fmt.Sprintf("%q is not `pkg.Name` or `pkg.Type.Field`", ref)
	}
	pkg, name, _ := strings.Cut(ref, ".")
	names, ok := decls.names[pkg]
	switch {
	case !ok:
		return fmt.Sprintf("%s: no directory under internal/ or cmd/ is named %s", ref, pkg)
	case names == nil:
		return fmt.Sprintf("%s: more than one directory is named %s", ref, pkg)
	case !names[name]:
		return fmt.Sprintf("%s: %s declares no const, var or struct field %s", ref, pkg, name)
	}
	return ""
}

// readDecls parses the Go files under internal/ and cmd/.
func readDecls(t *testing.T, root string) goDecls {
	t.Helper()
	d := goDecls{names: map[string]map[string]bool{}, tests: map[string]bool{}}
	dirs := map[string]string{} // base name -> directory
	fset := token.NewFileSet()
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(p, ".go") {
				return err
			}
			dir := filepath.Dir(p)
			base := filepath.Base(dir)
			f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			if strings.HasSuffix(p, "_test.go") {
				for _, decl := range f.Decls {
					if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
						d.tests[fn.Name.Name] = true
					}
				}
				return nil
			}
			if other, ok := dirs[base]; ok && other != dir {
				d.names[base] = nil
				return nil
			}
			dirs[base] = dir
			if _, ok := d.names[base]; !ok {
				d.names[base] = map[string]bool{}
			}
			if d.names[base] == nil {
				return nil
			}
			addDecls(d.names[base], f)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func addDecls(names map[string]bool, f *ast.File) {
	for _, decl := range f.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, s := range g.Specs {
			switch s := s.(type) {
			case *ast.ValueSpec:
				for _, n := range s.Names {
					names[n.Name] = true
				}
			case *ast.TypeSpec:
				st, ok := s.Type.(*ast.StructType)
				if !ok {
					continue
				}
				for _, fl := range st.Fields.List {
					for _, n := range fl.Names {
						names[s.Name.Name+"."+n.Name] = true
					}
				}
			}
		}
	}
}

func TestDesignLimitsNameConstants(t *testing.T) {
	root := repoRoot(t)
	text, err := os.ReadFile(filepath.Join(root, "docs", "DESIGN.md"))
	if err != nil {
		t.Fatal(err)
	}
	decls := readDecls(t, root)
	if !decls.names["store"]["Limits.Rooms"] || !decls.tests["TestDesignLimitsNameConstants"] {
		t.Fatal("the scan of internal/ did not find store.Limits.Rooms or this test; is it broken?")
	}
	for _, p := range limitsProblems(string(text), decls) {
		t.Errorf("docs/DESIGN.md: %s", p)
	}
}

// TestLimitsProblems pins limitsProblems on seeded tables, so a broken
// parse cannot pass by finding nothing wrong.
func TestLimitsProblems(t *testing.T) {
	decls := goDecls{
		names: map[string]map[string]bool{
			"store":     {"Limits.Rooms": true, "Limits.RecordBytes": true},
			"ui":        {"maxDraft": true},
			"apron-tui": {"maxToken": true},
			"twice":     nil,
		},
		tests: map[string]bool{"TestOnePast": true},
	}
	saved := knownLimits
	knownLimits = []string{"store.Limits.Rooms"}
	defer func() { knownLimits = saved }()

	table := func(rows ...string) string {
		return "| Limit | Constant | Test |\n|---|---|---|\n" + strings.Join(rows, "\n") + "\n\n"
	}
	good := table("| Rooms | `store.Limits.Rooms` | `TestOnePast` |")
	cases := []struct {
		name, text string
		want       []string // substrings, one per problem, in order
	}{
		{"good", "**Memory limits** x\n\n" + good + good + table("| Embeds | (planned) | (planned) |") + "---\n| a | b |\n", nil},
		{"no block", good, []string{"no line starts"}},
		{"stops at heading", "**Memory limits**\n" + good + "### 4.7\n" + good + good, []string{"found 1 tables"}},
		{"no columns", "**Memory limits**\n| Limit | Past it |\n|---|---|\n| a | b |\n\n" + good + good,
			[]string{`no "Constant" column`, `no "Test" column`}},
		{"bad refs", "**Memory limits**\n" + good + good + table(
			"| a | `nopkg.X` | `TestOnePast` |",
			"| b | `store.Missing` | `TestOnePast` |",
			"| c | `twice.X` | `TestOnePast` |",
			"| d | 5000 | `TestOnePast` |",
			"| e | `ui.maxDraft` | none |",
			"| f | `ui.maxDraft` | `TestGone` |",
			"| g | `ui.maxDraft` | `Gone` |",
			"| h | (planned) | `TestOnePast` |",
			"| i | `ui.max-Draft` | `TestOnePast` |",
		), []string{
			"no directory under internal/ or cmd/ is named nopkg",
			"store declares no const, var or struct field Missing",
			"more than one directory is named twice",
			"names no `pkg.Name`",
			"names no `TestX`",
			"declares func TestGone",
			`"Gone" is not a test name`,
			"a (planned) limit",
			"is not `pkg.Name`",
		}},
		{"three parts and a hyphen", "**Memory limits**\n" + good + good + table(
			"| a | `store.Limits.Missing` | `TestOnePast` |",
			"| b | `apron-tui.missing` | `TestOnePast` |",
			"| c | `apron-tui.maxToken`, `store.Limits.RecordBytes` | `TestOnePast` |",
		), []string{
			"store declares no const, var or struct field Limits.Missing",
			"apron-tui declares no const, var or struct field missing",
		}},
		{"escaped bar", "**Memory limits**\n" + good + good + table("| a \\| b | `store.Limits.RecordBytes` | `TestOnePast` |"), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := limitsProblems(c.text, decls)
			if len(got) != len(c.want) {
				t.Fatalf("got %d problems, want %d:\n%s", len(got), len(c.want), strings.Join(got, "\n"))
			}
			for k, w := range c.want {
				if !strings.Contains(got[k], w) {
					t.Errorf("problem %d = %q, want it to hold %q", k, got[k], w)
				}
			}
		})
	}
}

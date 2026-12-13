package main

import (
	"os"
	"path/filepath"
	"testing"
)

func testKinds(t *testing.T) *Kinds {
	t.Helper()
	k, err := loadKinds("testdata/kinds.json")
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestArea(t *testing.T) {
	k := testKinds(t)
	for _, c := range []struct {
		path string
		want Area
	}{
		{"internal/ui/view.go", ProductCode},
		{"cmd/apron-tui/main.go", ProductCode},
		{"internal/ui/view_test.go", ProductTest},
		{"internal/ui/testdata/golden/a.txt", ProductTest},
		{"internal/ui/testdata.go", ProductCode},
		{"internal/archtest/imports_test.go", ToolingArea},
		{"internal/archtest/helper.go", ToolingArea},
		{".claude/hooks/push-gate.py", ToolingArea},
		{"tools/roi/main.go", ToolingArea},
		{"Makefile", ToolingArea},
		{"lint/Makefile", DocsArea}, // only the root's: lint/ is not in this file
		{"docs/CHAINX.md", ToolingArea},
		{"docs/CHAIN-LOG.md", ToolingArea},
		{"docs/CHAIN/x.md", DocsArea}, // * does not cross a /
		{"docs/review/x.md", ToolingArea},
		{"docs/reviewer.md", DocsArea},
		{"CLAUDE.md", ToolingArea},
		{"docs/CLAUDE.md", DocsArea},
		{"docs/x.md", DocsArea},
		{"README.md", DocsArea},
		{"internalx/a.go", DocsArea},
	} {
		if got := k.Area(c.path); got != c.want {
			t.Errorf("Area(%q) = %d, want %d", c.path, got, c.want)
		}
	}
}

func pr(title string, files ...any) *PR {
	p := &PR{Title: title}
	for i := 0; i < len(files); i += 2 {
		p.Files = append(p.Files, struct {
			Path      string `json:"path"`
			Additions int    `json:"additions"`
			Deletions int    `json:"deletions"`
		}{files[i].(string), files[i+1].(int), 0})
	}
	return p
}

func TestClassify(t *testing.T) {
	k := testKinds(t)
	for _, c := range []struct {
		name string
		pr   *PR
		want Kind
	}{
		{"product lines win", pr("chore: x", "internal/ui/a.go", 10, "tools/a.go", 10), Product},
		{"tests count as product", pr("chore: x", "internal/ui/a_test.go", 10, "tools/a.go", 5), Product},
		{"tooling lines win", pr("chore: x", "internal/ui/a.go", 1, "tools/a.go", 10), Tooling},
		{"product title", pr("fix(ui): x", "internal/ui/a.go", 1, "tools/a.go", 10), Product},
		{"product scope in a comma list", pr("feat(hooks, client): x", "internal/client/a.go", 1, "tools/a.go", 10), Product},
		{"breaking change mark", pr("feat(apron-tui)!: x", "cmd/a.go", 1, "tools/a.go", 10), Product},
		{"upper case", pr("FIX(UI): x", "internal/ui/a.go", 1, "tools/a.go", 10), Product},
		{"scope must match whole", pr("fix(uix): x", "internal/ui/a.go", 1, "tools/a.go", 10), Tooling},
		{"type must be a product type", pr("docs(ui): x", "internal/ui/a.go", 1, "tools/a.go", 10), Tooling},
		{"no scope", pr("fix: x", "internal/ui/a.go", 1, "tools/a.go", 10), Tooling},
		{"M1 prefix", pr("m1.2 sign-in", "internal/auth/a.go", 1, "tools/a.go", 10), Product},
		{"title needs product lines", pr("fix(ui): x", "tools/a.go", 10), Tooling},
		{"tooling ties docs", pr("chore: x", "tools/a.go", 5, "README.md", 5), Tooling},
		{"docs", pr("docs: x", "tools/a.go", 4, "README.md", 5), Docs},
		{"archtest is tooling", pr("test(ui): x", "internal/archtest/a_test.go", 5, "README.md", 1), Tooling},
		{"no files", pr("chore: empty"), Tooling},
	} {
		if got, _ := k.Classify(c.pr); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	_, lines := k.Classify(pr("x", "internal/a.go", 3, "internal/a_test.go", 4, "tools/b.go", 5, "docs/x.md", 6))
	if lines != [4]int{3, 4, 5, 6} {
		t.Errorf("lines %v", lines)
	}
}

func TestLoadKindsErrors(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"not json":    "{",
		"no product":  `{"tooling":["tools/"]}`,
		"no tooling":  `{"product":["internal/"]}`,
		"bad pattern": `{"product":["internal/"],"tooling":["[x"]}`,
	} {
		f := filepath.Join(dir, "k.json")
		if err := os.WriteFile(f, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadKinds(f); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := loadKinds(filepath.Join(dir, "none.json")); err == nil {
		t.Error("missing file: no error")
	}
}

// The repository's own file loads, and sorts its own paths as its
// definitions say (it is read in tests only, never built in).
func TestRealKinds(t *testing.T) {
	k, err := loadKinds("../../.github/roi-kinds.json")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]Area{
		"internal/ui/view.go":      ProductCode,
		"internal/archtest/x.go":   ToolingArea,
		"docs/CHAINX.md":           ToolingArea,
		"docs/reviews/2026.md":     ToolingArea,
		"docs/health/x.md":         ToolingArea,
		"docs/journal/2026-12.md":  ToolingArea,
		"docs/chain/x.md":          ToolingArea,
		"handcheck/a.hc":           ToolingArea,
		"lint/go.mod":              ToolingArea,
		".github/roi-kinds.json":   ToolingArea,
		"docs/x.md":                DocsArea,
		"x.md":                     DocsArea,
		"cmd/apron-tui/a_test.go":  ProductTest,
		"internal/x/testdata/a.in": ProductTest,
		"go.mod":                   ProductCode,
		"go.sum":                   ProductCode,
		"protocol":                 ProductCode,
		".golangci.yml":            ToolingArea,
		".gitattributes":           ToolingArea,
		".gitignore":               ToolingArea,
		".gitmodules":              ToolingArea,
	} {
		if got := k.Area(path); got != want {
			t.Errorf("Area(%q) = %d, want %d", path, got, want)
		}
	}
	if !k.productTitle("feat(notify): bell") || !k.productTitle("M0.1 proto") || k.productTitle("fix(hooks): x") ||
		!k.productTitle("refactor(out): x") || !k.productTitle("test(hostile): x") ||
		!k.productTitle("refactor(fakeserver): x") || !k.productTitle("fix(conform): x") {
		t.Error("title rules")
	}
}

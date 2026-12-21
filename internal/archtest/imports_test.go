// Package archtest enforces the import rules of docs/DESIGN.md §2.
package archtest

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/laraande/apron-tui"

type pkg struct {
	ImportPath string   `json:"ImportPath"`
	Standard   bool     `json:"Standard"`
	Imports    []string `json:"Imports"`
	Deps       []string `json:"Deps"`
	// Of the package's _test.go files, in the package and in package x_test.
	TestImports  []string `json:"TestImports"`
	XTestImports []string `json:"XTestImports"`
}

func listPackages(t *testing.T) []pkg {
	t.Helper()
	cmd := exec.Command("go", "list", "-json=ImportPath,Standard,Imports,Deps,TestImports,XTestImports", module+"/...")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	var pkgs []pkg
	dec := jsontext.NewDecoder(bytes.NewReader(out))
	for {
		var p pkg
		err := json.UnmarshalDecode(dec, &p)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	if len(pkgs) == 0 {
		t.Fatal("go list returned no packages")
	}
	return pkgs
}

// short returns "proto" for module/internal/proto, "" outside internal/.
func short(path string) string {
	rest, ok := strings.CutPrefix(path, module+"/internal/")
	if !ok {
		return ""
	}
	return strings.SplitN(rest, "/", 2)[0]
}

func isStd(path string) bool {
	first := strings.SplitN(path, "/", 2)[0]
	return !strings.Contains(first, ".")
}

func isCharm(path string) bool {
	return strings.HasPrefix(path, "github.com/charmbracelet/") || strings.HasPrefix(path, "charm.land/")
}

// The rules of docs/DESIGN.md §2 that hold for the packages that exist so
// far; each package that lands is checked from its first commit.
func TestImportRules(t *testing.T) {
	charmOK := map[string]bool{"ui": true, "render": true, "vtembed": true, "notify": true}
	core := map[string]bool{"proto": true, "store": true, "auth": true, "persist": true, "client": true, "livetext": true}
	noUI := map[string]bool{"ui": true, "render": true, "vtembed": true}

	found := map[string]bool{}
	for _, p := range listPackages(t) {
		name := short(p.ImportPath)
		found[name] = true
		// No Charm import outside ui, render, vtembed, notify (§12 M0).
		// cmd/ counts as outside: it reaches Charm through ui.
		for _, imp := range p.Imports {
			if isCharm(imp) && !charmOK[name] {
				t.Errorf("%s imports %s; only ui, render, vtembed, notify may", p.ImportPath, imp)
			}
		}
		if core[name] {
			for _, dep := range p.Deps {
				if noUI[short(dep)] {
					t.Errorf("%s depends on %s (§2: core packages import nothing from ui, render, vtembed)", p.ImportPath, dep)
				}
				if isCharm(dep) {
					t.Errorf("%s depends on %s (§2: core packages import no Charm package)", p.ImportPath, dep)
				}
			}
		}
		if name == "proto" {
			if !strings.Contains(strings.Join(p.Deps, " "), "encoding/json/v2") {
				t.Errorf("proto deps %v lack encoding/json/v2; the listing is wrong", p.Deps)
			}
			for _, dep := range p.Deps {
				if !isStd(dep) {
					t.Errorf("proto depends on %s; it may import only the standard library (§2)", dep)
				}
			}
		}
		// sanitize is a leaf: render, vtembed, notify, out, and ui import it,
		// so it imports nothing of ours (§2).
		if name == "sanitize" {
			for _, imp := range p.Imports {
				if strings.HasPrefix(imp, module+"/") {
					t.Errorf("sanitize imports %s; it may import no package of this module (§2)", imp)
				}
			}
		}
		// out writes only sanitize.Safe (docs/DESIGN.md §2: out ──> sanitize).
		// config and persist import only safeopen, and safeopen is a leaf
		// (docs/DESIGN.md §2, §9.6). auth uses persist's private
		// file rules for the account store (docs/DESIGN.md §7.6, §9.6).
		// notify writes only its own sequences (docs/DESIGN.md §2: notify ──> sanitize).
		// out also writes render.Line values (Lines): render draws only sanitize.Safe text, its own SGR, and only render builds a Line (docs/DESIGN.md §2).
		// render draws only sanitize.Safe text (docs/DESIGN.md §2: render ──> sanitize).
		leafOf := map[string][]string{"out": {"sanitize", "render"}, "config": {"safeopen"}, "persist": {"safeopen"}, "safeopen": nil, "auth": {"proto", "persist"}, "notify": {"sanitize"}, "render": {"sanitize"}}
		if allowed, ok := leafOf[name]; ok {
			for _, imp := range p.Imports {
				if strings.HasPrefix(imp, module+"/") && !slices.Contains(allowed, short(imp)) {
					t.Errorf("%s imports %s; it may import only %v of this module (§2)", p.ImportPath, imp, allowed)
				}
			}
		}
	}
	// safeopen is imported by config and persist only (docs/DESIGN.md §2).
	for _, p := range listPackages(t) {
		for _, imp := range p.Imports {
			if short(imp) == "safeopen" && strings.HasPrefix(imp, module+"/") && short(p.ImportPath) != "config" && short(p.ImportPath) != "persist" {
				t.Errorf("%s imports %s; only config and persist may (§2)", p.ImportPath, imp)
			}
		}
	}
	for _, want := range []string{"proto", "sanitize", "out", "config", "auth", "persist", "safeopen", "debuglog", "client", "notify", "render"} {
		if !found[want] {
			t.Errorf("internal/%s not found; the package list is wrong", want)
		}
	}
}

// isStandard reports a standard-library import path: its first element has
// no dot (golang.org/x/... and github.com/... do).
func isStandard(path string) bool {
	return !strings.Contains(strings.SplitN(path, "/", 2)[0], ".")
}

// Tools (docs/DESIGN.md §2) are repo tooling that may move to a module of
// their own: a package under tools/ uses only the standard library, in
// its code and its tests, and nothing outside tools/ imports one.
func TestToolsStandalone(t *testing.T) {
	tools := module + "/tools/"
	found := false
	for _, p := range listPackages(t) {
		if !strings.HasPrefix(p.ImportPath, tools) {
			for _, imp := range slices.Concat(p.Deps, p.TestImports, p.XTestImports) {
				if strings.HasPrefix(imp, tools) {
					t.Errorf("%s depends on %s: nothing outside tools/ may use a tool", p.ImportPath, imp)
				}
			}
			continue
		}
		found = true
		for _, list := range [][]string{p.Deps, p.TestImports, p.XTestImports} {
			for _, imp := range list {
				// A package x_test file imports the package itself.
				if !isStandard(imp) && imp != p.ImportPath {
					t.Errorf("%s imports %s: tools use only the standard library (they may move to their own module; DESIGN §2)", p.ImportPath, imp)
				}
			}
		}
	}
	if !found {
		t.Error("no package under tools/: has the directory moved? Update this test and DESIGN §2")
	}
}

// internal/testutil (docs/DESIGN.md §2) is for tests: only a _test.go file
// or another testutil package imports one. hostile imports only the
// standard library, so the tests of any package, sanitize's too, can use
// it without a cycle.
func TestTestutilOnlyInTests(t *testing.T) {
	testutil := module + "/internal/testutil/"
	hostile := testutil + "hostile"
	found := false
	for _, p := range listPackages(t) {
		if p.ImportPath == hostile {
			found = true
			for _, imp := range p.Imports {
				if !isStandard(imp) {
					t.Errorf("%s imports %s; it may import only the standard library", p.ImportPath, imp)
				}
			}
		}
		if strings.HasPrefix(p.ImportPath, testutil) {
			continue
		}
		for _, imp := range p.Imports {
			if strings.HasPrefix(imp, testutil) {
				t.Errorf("%s imports %s outside its tests", p.ImportPath, imp)
			}
		}
	}
	if !found {
		t.Errorf("%s not found; the package list is wrong", hostile)
	}
}

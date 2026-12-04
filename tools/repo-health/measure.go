package main

import (
	"bytes"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The types of docs/health/README.md, in its order of precedence.
const (
	TestData    = "testdata"
	Tooling     = "tooling"
	Integration = "integration"
	TestInfra   = "testinfra"
	UnitTests   = "tests"
	Production  = "production"
	Website     = "website"
	CI          = "ci"
	Docs        = "docs"
)

// File is a counted file: its path (slash-separated, relative to the
// root), its type, and its lines: code lines for Go, raw lines otherwise.
type File struct {
	Path, Type string
	Lines      int
	Raw        int // its raw lines, for the biggest files
}

var buildTag = regexp.MustCompile(`(?m)^//go:build (?:integration|conformance)\b`)

// fileType gives the type of the file at rel with content b, or "" for a
// file that is not counted.
func fileType(rel string, b []byte) string {
	name := path.Base(rel)
	switch {
	case strings.Contains("/"+rel, "/testdata/") || strings.HasSuffix(name, ".golden"):
		return TestData
	case strings.HasSuffix(name, ".go"):
		switch {
		case strings.HasPrefix(rel, "tools/"):
			return Tooling
		case buildTag.Match(b):
			return Integration
		case strings.HasPrefix(rel, "internal/testutil/"), strings.HasPrefix(rel, "internal/archtest/"):
			return TestInfra
		case strings.HasSuffix(name, "_test.go"):
			return UnitTests
		}
		return Production
	case strings.HasPrefix(rel, "docs/mockups/"), strings.HasSuffix(name, ".tmpl"):
		return Website
	case strings.HasPrefix(rel, ".github/"):
		return CI
	case strings.HasSuffix(name, ".md"):
		return Docs
	}
	return ""
}

// codeLines counts the lines of Go source b that are not blank and do not
// start with "//". Lines end at "\n" only; block comments count as code.
func codeLines(b []byte) int {
	n := 0
	for _, l := range bytes.Split(b, []byte("\n")) {
		l = bytes.Trim(l, " \t\r")
		if len(l) > 0 && !bytes.HasPrefix(l, []byte("//")) {
			n++
		}
	}
	return n
}

// Walk counts the files under root, leaving out protocol/ (the spec) and
// .git, in path order. Links are not followed.
func Walk(root string) ([]File, error) {
	var out []File
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "protocol" || rel == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		t := fileType(rel, b)
		if t == "" {
			return nil
		}
		f := File{Path: rel, Type: t, Raw: bytes.Count(b, []byte("\n"))}
		f.Lines = f.Raw
		if strings.HasSuffix(rel, ".go") && t != TestData {
			f.Lines = codeLines(b)
		}
		out = append(out, f)
		return nil
	})
	return out, err
}

// Snapshot is one day's numbers, the JSON the site keeps in
// data/health/<date>.json.
type Snapshot struct {
	Date     string         `json:"date"`
	Commit   string         `json:"commit"`
	Lines    map[string]int `json:"lines"`
	Packages []Package      `json:"packages"`
	Clones   [][]string     `json:"clones"`    // each group's places, file:from,to
	Funcs    int            `json:"funcs"`     // production functions
	Cyclo    float64        `json:"avg_cyclo"` // their average cyclomatic complexity
	Hot      []Hot          `json:"hot"`       // over cognitive complexity 40
	Biggest  []Size         `json:"biggest"`   // the biggest production files
}

// Package is a folder's production and unit-test code lines.
type Package struct {
	Path  string `json:"path"`
	Code  int    `json:"code"`
	Tests int    `json:"tests"`
}

// Hot is a function over cognitive complexity 40.
type Hot struct {
	Score int    `json:"score"`
	Pkg   string `json:"pkg"`
	Func  string `json:"func"`
	At    string `json:"at"` // file:line
}

// Size is a file's raw lines.
type Size struct {
	File  string `json:"file"`
	Lines int    `json:"lines"`
}

// biggest is how many of the biggest files a snapshot keeps.
const biggest = 6

// Measure sums files into a snapshot, without the tools' numbers.
func Measure(files []File) Snapshot {
	s := Snapshot{Lines: map[string]int{}, Clones: [][]string{}, Hot: []Hot{}}
	pkgs := map[string]*Package{}
	for _, f := range files {
		s.Lines[f.Type] += f.Lines
		if f.Type != Production && f.Type != UnitTests {
			continue
		}
		dir := path.Dir(f.Path)
		p := pkgs[dir]
		if p == nil {
			p = &Package{Path: dir}
			pkgs[dir] = p
		}
		if f.Type == Production {
			p.Code += f.Lines
			s.Biggest = append(s.Biggest, Size{f.Path, f.Raw})
		} else {
			p.Tests += f.Lines
		}
	}
	for _, p := range pkgs {
		if p.Code > 0 { // a folder of tests alone is not a package of the app
			s.Packages = append(s.Packages, *p)
		}
	}
	sort.Slice(s.Packages, func(i, j int) bool {
		a, b := s.Packages[i], s.Packages[j]
		return a.Code > b.Code || a.Code == b.Code && a.Path < b.Path
	})
	sort.Slice(s.Biggest, func(i, j int) bool {
		a, b := s.Biggest[i], s.Biggest[j]
		return a.Lines > b.Lines || a.Lines == b.Lines && a.File < b.File
	})
	if len(s.Biggest) > biggest {
		s.Biggest = s.Biggest[:biggest]
	}
	return s
}

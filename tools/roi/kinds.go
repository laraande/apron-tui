package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Kind is what a pull request or a session was for.
type Kind int

const (
	Product Kind = iota
	Tooling
	Docs
)

// Area is where a changed file is.
type Area int

const (
	ProductCode Area = iota
	ProductTest
	ToolingArea
	DocsArea
)

// Kinds is the -kinds file: the repository's paths and title rules. A
// path entry ending in "/" is a directory and takes everything under it;
// any other entry is a path.Match pattern for the whole path ("Makefile",
// "docs/CHAIN*.md").
type Kinds struct {
	Product       []string `json:"product"`         // the product's trees
	ProductExcl   []string `json:"product_exclude"` // parts of them that are not the product
	Tooling       []string `json:"tooling"`
	Types         []string `json:"product_types"`          // commit types a product title starts with
	Scopes        []string `json:"product_scopes"`         // a product title's scopes
	TitlePrefixes []string `json:"product_title_prefixes"` // or a product title starts with one of these
}

func loadKinds(file string) (*Kinds, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	k := &Kinds{}
	if err := json.Unmarshal(b, k); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if len(k.Product) == 0 || len(k.Tooling) == 0 {
		return nil, fmt.Errorf("%s: needs product and tooling paths", file)
	}
	for _, p := range slices.Concat(k.Product, k.ProductExcl, k.Tooling) {
		if _, err := path.Match(p, ""); err != nil {
			return nil, fmt.Errorf("%s: bad pattern %q", file, p)
		}
	}
	return k, nil
}

// matches reports whether file p is under one of the entries.
func matches(p string, entries []string) bool {
	for _, e := range entries {
		if strings.HasSuffix(e, "/") {
			if strings.HasPrefix(p, e) {
				return true
			}
		} else if ok, _ := path.Match(e, p); ok {
			return true
		}
	}
	return false
}

// Area gives the area of file p: product code or tests (a _test.go file
// or anything under a testdata directory) in the product's trees, tooling,
// or docs, which is everything else.
func (k *Kinds) Area(p string) Area {
	if matches(p, k.Product) && !matches(p, k.ProductExcl) {
		if strings.HasSuffix(p, "_test.go") || slices.Contains(strings.Split(path.Dir(p), "/"), "testdata") {
			return ProductTest
		}
		return ProductCode
	}
	if matches(p, k.Tooling) {
		return ToolingArea
	}
	return DocsArea
}

var titleHead = regexp.MustCompile(`^([a-z]+)(?:\(([^)]*)\))?`)

// productTitle reports whether a title names product work: a product type
// with a product scope among its comma list ("fix(ui, client): …"), or a
// product title prefix ("M1.2 …"). Case does not matter.
func (k *Kinds) productTitle(title string) bool {
	t := strings.ToLower(title)
	for _, p := range k.TitlePrefixes {
		if strings.HasPrefix(t, strings.ToLower(p)) {
			return true
		}
	}
	m := titleHead.FindStringSubmatch(t)
	if m == nil || !slices.Contains(k.Types, m[1]) {
		return false
	}
	for _, s := range strings.Split(m[2], ",") {
		if slices.Contains(k.Scopes, strings.TrimSpace(s)) {
			return true
		}
	}
	return false
}

// PR is a pull request as `gh pr list --json
// number,title,createdAt,mergedAt,state,headRefName,changedFiles,files`
// writes it. gh lists at most 100 of its files; ChangedFiles (0 when not
// asked for) says how many it has, and run replaces a cut list with the
// whole one from -files when it has a longer one (readFiles).
type PR struct {
	Number       int    `json:"number"`
	Title        string `json:"title"`
	MergedAt     string `json:"mergedAt"`
	HeadRefName  string `json:"headRefName"`
	ChangedFiles int    `json:"changedFiles"`
	Files        []File `json:"files"`
}

// File is one changed file of a pull request.
type File struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// Classify gives pr's changed lines by area and its kind: product when it
// changes product lines and either they are at least its tooling lines or
// its title names product work (a title alone, with no product lines, is
// not enough); else tooling when its tooling lines are at least its docs
// lines; else docs.
func (k *Kinds) Classify(pr *PR) (Kind, [4]int) {
	var lines [4]int
	for _, f := range pr.Files {
		lines[k.Area(f.Path)] += f.Additions + f.Deletions
	}
	product := lines[ProductCode] + lines[ProductTest]
	switch {
	case product > 0 && (product >= lines[ToolingArea] || k.productTitle(pr.Title)):
		return Product, lines
	case lines[ToolingArea] >= lines[DocsArea]:
		return Tooling, lines
	default:
		return Docs, lines
	}
}

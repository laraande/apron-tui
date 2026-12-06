package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHasHandChecks(t *testing.T) {
	site := t.TempDir()
	if hasHandChecks(site) {
		t.Error("found with no handcheck/")
	}
	hc := filepath.Join(site, "handcheck")
	if err := os.MkdirAll(filepath.Join(hc, "pr-7"), 0o755); err != nil {
		t.Fatal(err)
	}
	if hasHandChecks(site) {
		t.Error("found with no list (handcheck/index.html)")
	}
	other := filepath.Join(t.TempDir(), "elsewhere.html")
	if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(hc, "index.html")); err != nil {
		t.Fatal(err)
	}
	if hasHandChecks(site) {
		t.Error("a link counted as the list")
	}
	if err := os.Remove(filepath.Join(hc, "index.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hc, "index.html"), []byte("list"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasHandChecks(site) {
		t.Error("the list not found")
	}
}

func TestJournalLinksHandChecks(t *testing.T) {
	for _, has := range []bool{false, true} {
		out, err := render("journal", Page{Repo: "a/b", HandChecks: has})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(out), `<a href="handcheck/">All published hand checks →</a>`); got != has {
			t.Errorf("HandChecks %v: link %v", has, got)
		}
	}
}

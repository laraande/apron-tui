package config

import (
	"bytes"
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"
)

// The starter file sets nothing (slice M2.2h6, decision 1A): it loads as
// a config.toml with every setting unset and no unknown key.
func TestTemplateSetsNothing(t *testing.T) {
	dir := cfgDir(t)
	write(t, filepath.Join(dir, ConfigFile), string(Template("1.2.3")), 0o600)
	c, err := LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Found || c.ASCII != nil || c.Notify != nil || c.NotifyAbout != nil || c.AwayAfter != 0 || c.IdleAfter != 0 || c.ReturnKey != "" || len(c.Unknown) > 0 {
		t.Errorf("the template set something: %+v", c)
	}
}

// Each commented-out line, with its "# " removed alone, loads and sets its
// key, with no unknown key: what the header tells the reader to do works
// for every setting.
func TestTemplateEachLineLoads(t *testing.T) {
	tmpl := string(Template("dev"))
	for _, s := range Settings {
		t.Run(s.Key, func(t *testing.T) {
			line := "# " + s.Key + " = " + s.Value + "\n"
			if strings.Count(tmpl, line) != 1 {
				t.Fatalf("the template has %q %d times", line, strings.Count(tmpl, line))
			}
			dir := cfgDir(t)
			write(t, filepath.Join(dir, ConfigFile), strings.Replace(tmpl, line, line[2:], 1), 0o600)
			c, err := LoadSettings(dir)
			if err != nil {
				t.Fatal(err)
			}
			set := map[string]bool{"notify": c.Notify != nil, "notify_about": c.NotifyAbout != nil,
				"away_after": c.AwayAfter != 0, "idle_after": c.IdleAfter != 0, "ascii": c.ASCII != nil, "mouse": c.Mouse != nil,
				"return_key": c.ReturnKey != "", "input_history_mib": c.InputHistoryMiB != nil, "up_edits_last": c.UpEditsLast != nil,
				"terminal_links": c.TerminalLinks != nil, "title_unread": c.TitleUnread != nil,
				"auto_pictures": c.AutoPictures != ""}
			if _, ok := set[s.Key]; !ok {
				t.Fatalf("%s is not checked here: add it to set", s.Key)
			}
			for k, v := range set {
				if v != (k == s.Key) {
					t.Errorf("%s set: %v", k, v)
				}
			}
			if len(c.Unknown) > 0 {
				t.Errorf("unknown keys %v", c.Unknown)
			}
		})
	}
}

// The template's comments fit the width (decision 6A), but for a word too
// long to wrap (the URL); it names the build (decision 8A) and the
// documentation (decision 7A); and its sections come in the table's order,
// each once.
func TestTemplateLayout(t *testing.T) {
	tmpl := string(Template("1.2.3"))
	for l := range strings.Lines(tmpl) {
		l = strings.TrimSuffix(l, "\n")
		if len(l) > templateWidth && !strings.Contains(l, SettingsURL) {
			t.Errorf("%d bytes: %q", len(l), l)
		}
		if l != "" && !strings.HasPrefix(l, "#") {
			t.Errorf("not a comment: %q", l)
		}
	}
	for _, want := range []string{"# apron-tui 1.2.3 created this file and never changes it.", "\n# " + SettingsURL + "\n"} {
		if !strings.Contains(tmpl, want) {
			t.Errorf("no %q in\n%s", want, tmpl)
		}
	}
	var secs []string
	for _, s := range Settings {
		if !slices.Contains(secs, s.Section) {
			secs = append(secs, s.Section)
		}
	}
	at := -1
	for _, s := range secs {
		h := "# --- " + s + " ---\n"
		if strings.Count(tmpl, h) != 1 || strings.Index(tmpl, h) < at {
			t.Errorf("section %q: missing, twice, or out of order", s)
		}
		at = strings.Index(tmpl, h)
	}
}

// Create makes the directory 0700 and the file 0600 with the template; a
// second Create, an existing file and a symlink whose target is missing
// are each left alone, with fs.ErrExist.
func TestCreate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "apron-tui")
	if err := Create(dir, "1.2.3"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ConfigFile)
	for p, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != want {
			t.Errorf("%s: mode %v, want %v", p, fi.Mode().Perm(), want)
		}
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, Template("1.2.3")) {
		t.Errorf("the file is not the template:\n%s", b)
	}
	if _, err := LoadSettings(dir); err != nil {
		t.Errorf("the created file does not load: %v", err)
	}

	write(t, path, "idle_after = \"15m\"\n", 0o600)
	if err := Create(dir, "1.2.3"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("over a file: %v, want fs.ErrExist", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "idle_after = \"15m\"\n" {
		t.Errorf("the file was changed: %q", b)
	}

	// A symlink into a dotfiles checkout whose target is missing: the
	// target is not created behind the link.
	dir2 := cfgDir(t)
	target := filepath.Join(t.TempDir(), "dotfiles", "config.toml")
	if err := os.Symlink(target, filepath.Join(dir2, ConfigFile)); err != nil {
		t.Fatal(err)
	}
	if err := Create(dir2, "dev"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("over a dangling symlink: %v, want fs.ErrExist", err)
	}
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the symlink's target was created: %v", err)
	}
}

// Create in a directory that cannot be written fails with its error, and
// leaves nothing behind.
func TestCreateUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	dir := cfgDir(t)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // best effort: so TempDir can clean up
	err := Create(dir, "dev")
	if err == nil || errors.Is(err, fs.ErrExist) {
		t.Errorf("err = %v, want a permission error", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ConfigFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("something was left: %v", err)
	}
}

// docs/CONFIGURATION.md's Settings section, which the template links to (decision
// 7A), is there under the anchor of SettingsURL and names every key.
// README.md keeps a Settings section that points to it: a config.toml
// written before the move links to README.md#settings.
func TestSettingsDoc(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs/CONFIGURATION.md"))
	if err != nil {
		t.Fatal(err)
	}
	anchor := SettingsURL[strings.LastIndex(SettingsURL, "#")+1:]
	re := regexp.MustCompile(`(?ms)^## Settings\n(.*?)(?:^## |\z)`)
	m := re.FindSubmatch(b)
	if anchor != "settings" || m == nil {
		t.Fatalf("docs/CONFIGURATION.md has no \"## Settings\" section for #%s", anchor)
	}
	for _, s := range Settings {
		if !bytes.Contains(m[1], []byte("`"+s.Key+"`")) {
			t.Errorf("docs/CONFIGURATION.md's Settings section does not name `%s`", s.Key)
		}
	}
	b, err = os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if m := re.FindSubmatch(b); m == nil || !bytes.Contains(m[1], []byte("(docs/CONFIGURATION.md#settings)")) {
		t.Error("README.md has no \"## Settings\" section linking to docs/CONFIGURATION.md#settings")
	}
}

// A version with a line break or controls (it comes from -ldflags) stays
// in its comment (the code review).
func TestTemplateVersionOneLine(t *testing.T) {
	dir := cfgDir(t)
	write(t, filepath.Join(dir, ConfigFile), string(Template("1.0\nascii = false\x1b[2J")), 0o600)
	c, err := LoadSettings(dir)
	if err != nil || c.ASCII != nil {
		t.Errorf("the version set something: %+v, %v", c, err)
	}
	if !strings.Contains(string(Template("1.0\x1b[2J")), "# apron-tui 1.0[2J created") {
		t.Errorf("controls kept:\n%s", Template("1.0\x1b[2J"))
	}
}

// Create refuses a directory other users may write, as every command does
// (V-S-7), and writes nothing (the spec review).
func TestCreateUnsafeDir(t *testing.T) {
	dir := cfgDir(t)
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := Create(dir, "dev"); !errors.Is(err, ErrUnsafe) {
		t.Errorf("err = %v, want ErrUnsafe", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ConfigFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("written: %v", err)
	}
}

// The starter config.toml as written (slice M2.2h6), pinned whole so
// that a change to the settings table shows in review (input_history_mib
// in Typing, slice M2.3e).
func TestTemplateGolden(t *testing.T) {
	golden.RequireEqual(t, Template("1.2.3"))
}

// The STANDARDS wrap property for wrapWords, over random text and widths
// (in bytes): no line longer than the width but a single word longer than
// it; every word kept, in order; no empty line, unless the text has no
// word; and no line ended early, when the next word still fit on it. The
// words are longer than any width, short, and of wide runes; the widths
// go down to 1 and below.
func TestWrapWordsProperty(t *testing.T) {
	parts := []string{"a", "word", "longerwordthananywidthtried", " ", " ", " ", "\n", "漢", "字字", "é", "🙂"}
	r := rand.New(rand.NewPCG(5, 6))
	for range 3000 {
		var b strings.Builder
		for range r.IntN(30) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		in, w := b.String(), r.IntN(27)-1
		lines, want := wrapWords(in, w), strings.Fields(in)
		var got []string
		for i, l := range lines {
			words := strings.Fields(l)
			if l != strings.Join(words, " ") {
				t.Fatalf("width %d: %q is not words with one space between (from %q)", w, l, in)
			}
			if len(l) > w && len(words) > 1 {
				t.Fatalf("width %d: %q is %d bytes (from %q)", w, l, len(l), in)
			}
			if len(words) == 0 && len(want) > 0 {
				t.Fatalf("width %d: an empty line in %q (from %q)", w, lines, in)
			}
			if i > 0 {
				if prev := lines[i-1]; len(prev)+1+len(words[0]) <= w {
					t.Fatalf("width %d: %q ends before %q, which fits (from %q)", w, prev, words[0], in)
				}
			}
			got = append(got, words...)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("width %d: words %q, want %q", w, got, want)
		}
	}
}

package signin

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/out"
)

// nextPaste runs in as a prompt does, until it has something.
func nextPaste(t *testing.T, in *pasteInput) (text string, ev pasteEvent) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for ev == pasteReading {
		select {
		case <-in.quietC():
			text, ev = in.quietDone()
		case b, ok := <-in.input():
			_, text, ev = in.read(b, ok)
		case <-deadline:
			t.Fatal("no paste")
		}
	}
	return text, ev
}

// pasteInput takes a paste over several reads, Enter, a lone Esc after its
// quiet time, the cancel keys, and the end of input (docs/DESIGN.md §7.3
// "The paste").
func TestPasteInput(t *testing.T) {
	for _, tt := range []struct {
		name  string
		reads []string
		end   bool
		text  string
		ev    pasteEvent
		quiet bool // only the quiet time completes it
	}{
		{name: "paste over two reads", reads: []string{"\x1b[200~code=C&", "state=S\x1b[201~"}, text: "code=C&state=S", ev: pasteDone},
		{name: "Enter", reads: []string{"\r"}, ev: pasteDone, quiet: true},
		{name: "typed with Enter", reads: []string{"abc", "\r"}, text: "abc", ev: pasteDone, quiet: true},
		{name: "lone Esc", reads: []string{"\x1b"}, ev: pasteCancelled, quiet: true},
		{name: "Ctrl+C", reads: []string{"ab\x03"}, ev: pasteCancelled},
		{name: "end with text", reads: []string{"abc"}, end: true, text: "abc", ev: pasteDone},
		{name: "end with a held Esc after text", reads: []string{"abc\x1b"}, end: true, ev: pasteCancelled},
		{name: "end with nothing", end: true, ev: pasteEnded},
		{name: "end with a held Enter", reads: []string{"\r"}, end: true, ev: pasteEnded},
		{name: "end with a held Esc", reads: []string{"\x1b"}, end: true, ev: pasteEnded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			keys := make(chan []byte, 4)
			for _, r := range tt.reads {
				keys <- []byte(r)
			}
			if tt.end {
				close(keys)
			}
			in := newPasteInput(keys)
			defer in.stop()
			start := time.Now()
			text, ev := nextPaste(t, in)
			if text != tt.text || ev != tt.ev {
				t.Errorf("%q, %d; want %q, %d", text, ev, tt.text, tt.ev)
			}
			if d := time.Since(start); tt.quiet && d < auth.QuietTime {
				t.Errorf("after %v, before the quiet time", d)
			}
			if in.ended != tt.end {
				t.Errorf("ended %v", in.ended)
			}
		})
	}
}

// The end of input is reported each time the input is read, and a prompt
// that leaves it reads it no more.
func TestPasteInputEnded(t *testing.T) {
	keys := make(chan []byte, 1)
	keys <- []byte("abc")
	close(keys)
	in := newPasteInput(keys)
	defer in.stop()
	if text, ev := nextPaste(t, in); text != "abc" || ev != pasteDone {
		t.Fatalf("%q, %d", text, ev)
	}
	for range 3 {
		if text, ev := nextPaste(t, in); text != "" || ev != pasteEnded {
			t.Fatalf("%q, %d", text, ev)
		}
	}
	in.leave()
	if in.input() != nil {
		t.Error("the input is still read")
	}
}

// The token prompt's input ends with a text that it refuses: the fault, then
// cancelled, with no wait on the input that has ended.
func TestPromptTokenEndsWithRefusedText(t *testing.T) {
	for _, tt := range []struct{ name, text, fault string }{
		{"too long", strings.Repeat("a", auth.MaxPaste+1), "the token is too long for this prompt"},
		{"non-ASCII", "tökén", "this prompt takes only printable ASCII"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			keys := make(chan []byte, 1)
			keys <- []byte(tt.text)
			close(keys)
			e := &syncBuf{}
			p := out.New(e)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			token, err := PromptToken(ctx, keys, p, func() { p.Printf("") })
			if token != "" || !errors.Is(err, ErrCancelled) || !strings.Contains(e.String(), tt.fault) {
				t.Errorf("token %q, err %v:\n%s", token, err, e.String())
			}
		})
	}
}

// pasteNames lists what src names of the paste reader and its quiet time,
// under whatever name it imports internal/auth.
func pasteNames(t *testing.T, name, src string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, im := range f.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); p != "github.com/laraande/apron-tui/internal/auth" {
			continue
		}
		local := "auth"
		if im.Name != nil {
			local = im.Name.Name
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok && x.Name == local {
					found = append(found, n.Sel.Name)
				}
			case *ast.Ident:
				if local == "." {
					found = append(found, n.Name)
				}
			}
			return true
		})
	}
	return slices.DeleteFunc(found, func(s string) bool { return s != "PasteReader" && s != "QuietTime" })
}

// One file holds the paste loop: no other one in this package reads pastes
// or times their quiet itself.
func TestOnlyPasteInputReadsPastes(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		found := pasteNames(t, name, string(src))
		if name == "paste.go" {
			if !slices.Contains(found, "PasteReader") || !slices.Contains(found, "QuietTime") {
				t.Errorf("paste.go names only %v", found)
			}
		} else if len(found) > 0 {
			t.Errorf("%s names %v: a prompt takes pastes through pasteInput", name, found)
		}
	}
}

func TestPasteNames(t *testing.T) {
	const imp = "package p\nimport %s\"github.com/laraande/apron-tui/internal/auth\"\n"
	for _, tt := range []struct {
		name, alias, body string
		want              int
	}{
		{"plain", "", "var pr auth.PasteReader\nvar d = auth.QuietTime", 2},
		{"alias", "a ", "var pr a.PasteReader", 1},
		{"dot", ". ", "var d = QuietTime", 1},
		{"a comment", "", "// auth.PasteReader\nvar n = auth.MaxPaste", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := strings.Replace(imp, "%s", tt.alias, 1) + tt.body
			if got := pasteNames(t, "p.go", src); len(got) != tt.want {
				t.Errorf("%v", got)
			}
		})
	}
}

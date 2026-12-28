package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/ui"
)

// picTerminal is a fake terminal: it keeps what the UI writes and answers
// the UI's queries into in, in their order, as a terminal does.
//
// It is a real one for its size alone: Bubble Tea reads that from it before
// anything is drawn. For an output that is no terminal Bubble Tea reports the
// size 0x0 from a goroutine of its own, which can come after a size written
// into in and undo it: then nothing is ever drawn.
type picTerminal struct {
	*os.File
	in    *os.File
	kitty bool // answers the kitty graphics query, as rex does
	sixel bool // its device attributes report Sixel

	mu   sync.Mutex
	out  bytes.Buffer
	read int // the bytes of out whose queries are answered
}

const (
	kittyQuery = "\x1b_G" // with a=q; a picture's own begins the same
	nameQuery  = "\x1b[>0q"
	attrsQuery = "\x1b[c"
)

func (p *picTerminal) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.Write(b)
}

func (p *picTerminal) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()
}

// tail is the end of what the UI wrote, quoted, for a failure's message.
func (p *picTerminal) tail() string {
	const most = 2000
	s := p.String()
	return fmt.Sprintf("%d bytes written, the last: %q", len(s), s[max(0, len(s)-most):])
}

// answer answers the queries written since the last call.
func (p *picTerminal) answer(t *testing.T) {
	t.Helper()
	for s := p.String(); ; {
		at, query := -1, ""
		for _, q := range []string{kittyQuery, nameQuery, attrsQuery} {
			if i := strings.Index(s[p.read:], q); i >= 0 && (at < 0 || i < at) {
				at, query = i, q
			}
		}
		if at < 0 {
			return
		}
		rest := s[p.read+at:]
		reply := ""
		switch query {
		case kittyQuery:
			end := strings.Index(rest, "\x1b\\")
			if end < 0 {
				return // the rest is still to come
			}
			keys, _, _ := strings.Cut(strings.TrimPrefix(rest[:end], kittyQuery), ";")
			if p.kitty && strings.Contains(","+keys+",", ",a=q,") {
				for k := range strings.SplitSeq(keys, ",") {
					if strings.HasPrefix(k, "i=") {
						reply = kittyQuery + k + ";OK\x1b\\"
					}
				}
			}
		case nameQuery:
			if p.kitty { // else a multiplexer stands between, and says no name
				reply = "\x1bP>|rex 1.0.1\x1b\\"
			}
		case attrsQuery:
			reply = "\x1b[?62;22c"
			if p.sixel {
				reply = "\x1b[?62;4;22c"
			}
		}
		p.read += at + len(query)
		if _, err := p.in.WriteString(reply); err != nil {
			t.Fatal(err)
		}
	}
}

// kittyDrawn reports whether s holds a kitty graphics command other than the
// query (a=q).
func kittyDrawn(s string) bool {
	for {
		_, rest, ok := strings.Cut(s, kittyQuery)
		if !ok {
			return false
		}
		cmd, after, _ := strings.Cut(rest, "\x1b\\")
		keys, _, _ := strings.Cut(cmd, ";")
		if !strings.Contains(","+keys+",", ",a=q,") {
			return true
		}
		s = after
	}
}

// sixelDrawn is the start of a Sixel picture.
var sixelDrawn = regexp.MustCompile(`\x1bP[0-9;]*q`)

// Where TERM_PROGRAM is rex, a picture opened with p is drawn with kitty
// graphics only when the terminal says that it draws them and has 256 colors
// or more; else with Sixel if the terminal reports it, else coarse with
// half-blocks, never blank (docs/DESIGN.md §8.10).
// An answer later than Bubble Tea waits (a second) still makes it sharp.
func TestRexPicturesFollowTheTerminal(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := range 64 * 64 {
		img.Set(i%64, i/64, color.RGBA{R: 200, G: uint8(i / 64), A: 255})
	}
	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name            string
		term, colorterm string
		answers, kitty  bool
		late            bool // answers only once a picture is drawn
		sixel           bool
	}{
		{"rex", "xterm-256color", "truecolor", true, true, false, false},
		{"rex with 256 colors", "xterm-256color", "", true, true, false, false},
		{"rex with 16 colors", "xterm", "", true, false, false, false},
		{"no answer about graphics", "xterm-256color", "truecolor", false, false, false, false},
		{"no answer about graphics, Sixel", "xterm-256color", "truecolor", false, false, false, true},
		{"rex answers late", "xterm-256color", "truecolor", true, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range map[string]string{"TERM_PROGRAM": "rex", "TERM": tc.term, "COLORTERM": tc.colorterm,
				"TTY_FORCE": "1", "LANG": "en_US.UTF-8", "LC_ALL": "", "LC_CTYPE": "", "LC_TERMINAL": "",
				"TMUX": "", "STY": "", "NO_COLOR": "", "CLICOLOR": "", "CLICOLOR_FORCE": "",
				// Either one promises true color, whatever TERM says.
				"WT_SESSION": "", "GOOGLE_CLOUD_SHELL": ""} {
				t.Setenv(k, v)
			}
			// The picture is on the chat server's own address.
			fs := fakeserver.Start(t)
			back, err := url.Parse("http" + strings.TrimPrefix(fs.URL, "ws"))
			if err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			mux.Handle("/", httputil.NewSingleHostReverseProxy(back))
			mux.HandleFunc("/pic.png", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(file.Bytes()) })
			front := httptest.NewServer(mux)
			defer front.Close()
			address := "ws" + strings.TrimPrefix(front.URL, "http") + "/"
			sess, err := client.New(client.Config{Address: address})
			if err != nil {
				t.Fatal(err)
			}

			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			defer w.Close()
			_, tty := openPTY(t, 100, 30)
			term := &picTerminal{File: tty, in: w, kitty: tc.answers, sixel: tc.sixel}
			opts := uiOptions(uiEnv{getenv: os.Getenv}, t.TempDir(), config.Config{})
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() { done <- ui.RunShell(ctx, r, term, []ui.Server{{Address: address, Session: sess}}, opts) }()
			defer func() {
				cancel()
				select {
				case err := <-done:
					if err != nil {
						t.Errorf("RunShell: %v", err)
					}
				case <-time.After(10 * time.Second):
					t.Error("RunShell did not return")
				}
			}()
			hold := false // the terminal keeps its answers
			until := func(what string, ok func(out string) bool) {
				t.Helper()
				for deadline := time.Now().Add(20 * time.Second); !ok(term.String()); time.Sleep(10 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("no %s; %s", what, term.tail())
					}
					if !hold {
						term.answer(t)
					}
				}
			}
			send := func(s string) {
				t.Helper()
				if _, err := w.WriteString(s); err != nil {
					t.Fatal(err)
				}
			}

			c := fs.Accept()
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"],"title":"Fake"}`)
			c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
			c.Reply(c.Expect("room_list").ID, `{"joined":[{"room_id":"general","title":"General","log_id":"1",`+
				`"latest_log_id":"10","history_log_id":"1"}]}`)
			pic := front.URL + "/pic.png"
			msg, err := json.Marshal(map[string]any{"message_id": "10", "log_id": "10", "room_id": "general",
				"from": map[string]any{"user_id": "bob"}, "body": map[string]any{"text": "a picture",
					"embeds": []any{map[string]any{"kind": "upload", "title": "pic.png", "url": pic,
						"og": map[string]any{"image": map[string]any{"url": pic}}}}}})
			if err != nil {
				t.Fatal(err)
			}
			c.Reply(c.Take("history", `{"room_id":"general"}`).ID, `{"messages":[`+string(msg)+`],"first_log_id":"10",`+
				`"last_log_id":"10","more":false,"latest_log_id":"10","history_log_id":"1"}`)
			until("message", func(out string) bool { return strings.Contains(out, "pic.png") })
			send("\x1b[A") // up: selects the message
			until("p in the card", func(out string) bool { return strings.Contains(out, "p: preview") })
			hold = tc.late
			send("p")
			until("picture", func(out string) bool {
				return kittyDrawn(out) || sixelDrawn.MatchString(out) || strings.Contains(out, "▀")
			})
			if tc.late {
				if kittyDrawn(term.String()) {
					t.Error("kitty graphics before the terminal said that it draws them")
				}
				hold = false
			}
			// On a slow machine the answers can come after Bubble Tea has
			// stopped waiting: the coarse picture is drawn first.
			if tc.kitty {
				until("sharp picture", kittyDrawn)
			}
			if got := sixelDrawn.MatchString(term.String()); got != tc.sixel {
				t.Errorf("drawn with Sixel: %v, want %v", got, tc.sixel)
			}
			if tc.sixel && strings.Contains(term.String(), "▀") {
				t.Error("drawn with half-blocks where the terminal reports Sixel")
			}
			if got := kittyDrawn(term.String()); got != tc.kitty {
				t.Errorf("drawn with kitty graphics: %v, want %v", got, tc.kitty)
			}
		})
	}
}
